package relay

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/binary"
	"encoding/pem"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"golang.org/x/crypto/ssh"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func startMockSSHServer(t *testing.T, allowPass string, allowPub ssh.PublicKey, files map[string][]byte) (string, int, func()) {
	t.Helper()
	_, hostPriv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	hostSigner, err := ssh.NewSignerFromKey(hostPriv)
	if err != nil {
		t.Fatalf("signer from host key: %v", err)
	}

	cfg := &ssh.ServerConfig{
		PasswordCallback: func(c ssh.ConnMetadata, pass []byte) (*ssh.Permissions, error) {
			if c.User() == "relayuser" && string(pass) == allowPass {
				return &ssh.Permissions{}, nil
			}
			return nil, errors.New("invalid password")
		},
		PublicKeyCallback: func(c ssh.ConnMetadata, pub ssh.PublicKey) (*ssh.Permissions, error) {
			if allowPub != nil && c.User() == "relayuser" && bytes.Equal(pub.Marshal(), allowPub.Marshal()) {
				return &ssh.Permissions{}, nil
			}
			return nil, errors.New("invalid pubkey")
		},
	}
	cfg.AddHostKey(hostSigner)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen loopback ssh: %v", err)
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			nConn, err := ln.Accept()
			if err != nil {
				return
			}
			go func(c net.Conn) {
				defer c.Close()
				_, chans, reqs, err := ssh.NewServerConn(c, cfg)
				if err != nil {
					return
				}
				go ssh.DiscardRequests(reqs)
				for newChan := range chans {
					if newChan.ChannelType() != "session" {
						_ = newChan.Reject(ssh.UnknownChannelType, "unknown")
						continue
					}
					ch, requests, err := newChan.Accept()
					if err != nil {
						continue
					}
					go func(channel ssh.Channel, in <-chan *ssh.Request) {
						defer channel.Close()
						for req := range in {
							if req.Type != "exec" {
								if req.WantReply {
									_ = req.Reply(false, nil)
								}
								continue
							}
							if len(req.Payload) < 4 {
								_ = req.Reply(false, nil)
								continue
							}
							cmdLen := binary.BigEndian.Uint32(req.Payload[:4])
							cmd := string(req.Payload[4 : 4+cmdLen])
							_ = req.Reply(true, nil)

							exitCode := uint32(0)
							switch {
							case cmd == "true" || strings.Contains(cmd, "/okdir"):
								exitCode = 0
							case strings.HasPrefix(cmd, "test -d "):
								_, _ = channel.Stderr().Write([]byte("no such dir\n"))
								exitCode = 1
							case strings.HasPrefix(cmd, "cat -- "):
								found := false
								for k, content := range files {
									if strings.Contains(cmd, k) {
										_, _ = channel.Write(content)
										found = true
										break
									}
								}
								if !found {
									_, _ = channel.Stderr().Write([]byte("file not found\n"))
									exitCode = 1
								}
							default:
								exitCode = 1
							}
							status := make([]byte, 4)
							binary.BigEndian.PutUint32(status, exitCode)
							_, _ = channel.SendRequest("exit-status", false, status)
							return
						}
					}(ch, requests)
				}
			}(nConn)
		}
	}()

	host, portStr, _ := net.SplitHostPort(ln.Addr().String())
	port, _ := strconv.Atoi(portStr)
	return host, port, func() {
		_ = ln.Close()
		<-done
	}
}

func TestPhase30_SSHAdapterMockLoopback(t *testing.T) {
	// Validation checks
	if _, err := NewSFTPRsyncAdapter(Config{}); err == nil {
		t.Fatalf("expected error on empty ssh_host")
	}
	if _, err := NewSFTPRsyncAdapter(Config{SSHHost: "127.0.0.1"}); err == nil {
		t.Fatalf("expected error on empty transfer_user")
	}
	if _, err := NewSFTPRsyncAdapter(Config{SSHHost: "127.0.0.1", TransferUser: "u"}); err == nil {
		t.Fatalf("expected error on missing key and password")
	}

	// Generate temporary Ed25519 client keypair
	pubRaw, privRaw, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("gen client ed25519: %v", err)
	}
	sshPub, err := ssh.NewPublicKey(pubRaw)
	if err != nil {
		t.Fatalf("ssh pubkey: %v", err)
	}
	pemBlock, err := ssh.MarshalPrivateKey(privRaw, "")
	if err != nil {
		t.Fatalf("marshal privkey: %v", err)
	}
	keyPath := filepath.Join(t.TempDir(), "id_ed25519")
	if err := os.WriteFile(keyPath, pem.EncodeToMemory(pemBlock), 0600); err != nil {
		t.Fatalf("write key file: %v", err)
	}

	payload := []byte("mock-anime-episode-stream-payload-0123456789")
	host, port, stop := startMockSSHServer(t, "pass123", sshPub, map[string][]byte{
		"ep01.mkv": payload,
	})
	defer stop()

	// Password auth adapter
	ad, err := NewSFTPRsyncAdapter(Config{
		SSHHost:      host,
		SSHPort:      port,
		TransferUser: "relayuser",
		TransferPass: "pass123",
	})
	if err != nil {
		t.Fatalf("NewSFTPRsyncAdapter failed: %v", err)
	}
	if ad.Mode() != TransferModeSFTPRsync {
		t.Fatalf("Mode() = %q, want %q", ad.Mode(), TransferModeSFTPRsync)
	}
	if err := ad.TestConnection(context.Background()); err != nil {
		t.Fatalf("TestConnection (no remoteDir) failed: %v", err)
	}

	// With valid remoteDir
	ad.remoteDir = "/okdir"
	if err := ad.TestConnection(context.Background()); err != nil {
		t.Fatalf("TestConnection (/okdir) failed: %v", err)
	}
	// With missing remoteDir
	ad.remoteDir = "/missing"
	if err := ad.TestConnection(context.Background()); err == nil {
		t.Fatalf("TestConnection (/missing) expected error")
	}
	ad.remoteDir = "/okdir"

	// Transfer validation errors
	if _, err := ad.Transfer(context.Background(), TransferRequest{}); err == nil {
		t.Fatalf("Transfer empty files expected error")
	}
	if _, err := ad.Transfer(context.Background(), TransferRequest{Files: []TransferFile{{RelPath: "a.mkv", Size: 1}}}); err == nil {
		t.Fatalf("Transfer empty stage dir expected error")
	}

	// transferViaSSHStream success (password set -> skips rsync, runs pure Go SSH stream)
	stageDir := t.TempDir()
	var progressCalled bool
	res, err := ad.Transfer(context.Background(), TransferRequest{
		RemoteSavePath: "/downloads",
		LocalStageDir:  stageDir,
		Files:          []TransferFile{{RelPath: "ep01.mkv", Size: int64(len(payload))}},
		OnProgress: func(transferred, speed int64) {
			progressCalled = true
		},
	})
	if err != nil {
		t.Fatalf("Transfer via SSH stream failed: %v", err)
	}
	if !progressCalled || len(res.Files) != 1 || res.Files[0].ActualSize != int64(len(payload)) {
		t.Fatalf("unexpected SSH transfer result: %+v progress=%v", res, progressCalled)
	}
	gotBytes, err := os.ReadFile(res.Files[0].StagePath)
	if err != nil || !bytes.Equal(gotBytes, payload) {
		t.Fatalf("staged file mismatch: err=%v len=%d", err, len(gotBytes))
	}

	// Remote cat failure should fail cleanly
	if _, err := ad.Transfer(context.Background(), TransferRequest{
		RemoteSavePath: "/downloads",
		LocalStageDir:  t.TempDir(),
		Files:          []TransferFile{{RelPath: "notfound.mkv", Size: 10}},
	}); err == nil {
		t.Fatalf("expected error when remote cat fails")
	}

	// Key-based dialSSH + bad key path + bad password
	keyAd, err := NewSFTPRsyncAdapter(Config{
		SSHHost:      host,
		SSHPort:      port,
		TransferUser: "relayuser",
		SSHKeyPath:   keyPath,
		TransferPass: "pass123",
	})
	if err != nil {
		t.Fatalf("key adapter create failed: %v", err)
	}
	if err := keyAd.TestConnection(context.Background()); err != nil {
		t.Fatalf("key auth TestConnection failed: %v", err)
	}
	badKeyAd := &SFTPRsyncAdapter{sshHost: host, sshPort: port, username: "relayuser", sshKeyPath: filepath.Join(t.TempDir(), "missing.key")}
	if _, err := badKeyAd.dialSSH(context.Background()); err == nil {
		t.Fatalf("missing key file should fail dialSSH")
	}
	badPassAd := &SFTPRsyncAdapter{sshHost: host, sshPort: port, username: "relayuser", password: "wrong"}
	if _, err := badPassAd.dialSSH(context.Background()); err == nil {
		t.Fatalf("wrong password should fail dialSSH")
	}
}

func TestPhase30_StagePathsAndHandoff(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.mkv")
	dst := filepath.Join(dir, "dst.mkv")
	if err := os.WriteFile(src, []byte("video-content"), 0644); err != nil {
		t.Fatalf("write src: %v", err)
	}
	if err := copyAndSwapFile(src, dst); err != nil {
		t.Fatalf("copyAndSwapFile failed: %v", err)
	}
	if _, err := os.Stat(src); !os.IsNotExist(err) {
		t.Fatalf("expected src removed after copyAndSwapFile")
	}
	if err := copyAndSwapFile(filepath.Join(dir, "missing.mkv"), dst); err == nil {
		t.Fatalf("copyAndSwapFile missing src should fail")
	}

	// removeTempFileWithLog on non-empty dir triggers warning branch without panic
	nonEmpty := filepath.Join(dir, "nonempty")
	_ = os.MkdirAll(nonEmpty, 0755)
	_ = os.WriteFile(filepath.Join(nonEmpty, "f"), []byte("x"), 0644)
	removeTempFileWithLog(nonEmpty, "test-dir")
	removeTempFileWithLog(filepath.Join(dir, "does-not-exist"), "missing")

	// writeStreamAtomically success & cancelled ctx
	outPath := filepath.Join(dir, "sub", "ep.mkv")
	n, err := writeStreamAtomically(context.Background(), bytes.NewReader([]byte("hello-stream")), outPath, 0, nil)
	if err != nil || n != 12 {
		t.Fatalf("writeStreamAtomically failed: n=%d err=%v", n, err)
	}
	canceledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := writeStreamAtomically(canceledCtx, bytes.NewReader([]byte("abc")), filepath.Join(dir, "cancel.mkv"), 0, nil); err == nil {
		t.Fatalf("writeStreamAtomically canceled ctx expected error")
	}
	// Dest is an existing directory -> rename fails
	if _, err := writeStreamAtomically(context.Background(), bytes.NewReader([]byte("abc")), nonEmpty, 0, nil); err == nil {
		t.Fatalf("writeStreamAtomically onto non-empty dir expected error")
	}

	// handoffToOrganizer with SQLite + event bus
	db := openRelayPhase30DB(t)
	sub := database.Subscription{TitleCN: "Frieren"}
	_ = db.Create(&sub).Error
	ep1 := database.Episode{SubscriptionID: sub.ID, Title: "Ep1", Status: "downloading", TorrentHash: "abc123"}
	ep2 := database.Episode{SubscriptionID: sub.ID, Title: "Ep2", Status: "organized", TorrentHash: "abc123"}
	ep3 := database.Episode{SubscriptionID: sub.ID, Title: "Ep3", Status: "downloading"}
	_ = db.Create(&ep1).Error
	_ = db.Create(&ep2).Error
	_ = db.Create(&ep3).Error

	bus := &captureEventBus{}
	mgr := &Manager{bus: bus, now: time.Now}
	mgr.handoffToOrganizer(context.Background(), nil, database.RelayTask{}, nil) // nil db no-op

	installed := []installedFile{{RelPath: "ep01.mkv", FinalPath: filepath.Join(dir, "ep01.mkv"), Size: 1024, ModTime: time.Now().Unix()}}
	mgr.handoffToOrganizer(context.Background(), db, database.RelayTask{Model: gorm.Model{ID: 1}, LocalHash: "ABC123", LocalSavePath: dir}, installed)
	var updated database.Episode
	_ = db.First(&updated, ep1.ID).Error
	if updated.Status != "downloaded" || updated.SourceFile != "ep01.mkv" || len(bus.events) != 1 {
		t.Fatalf("handoff by hash unexpected: status=%q src=%q events=%d", updated.Status, updated.SourceFile, len(bus.events))
	}

	// Fallback by EpisodeID
	mgr.handoffToOrganizer(context.Background(), db, database.RelayTask{Model: gorm.Model{ID: 2}, EpisodeID: ep3.ID, LocalSavePath: dir}, installed)
	_ = db.First(&updated, ep3.ID).Error
	if updated.Status != "downloaded" || len(bus.events) != 2 {
		t.Fatalf("handoff by EpisodeID unexpected: status=%q events=%d", updated.Status, len(bus.events))
	}
}

type captureEventBus struct {
	events []core.Event
}

func (b *captureEventBus) Publish(e core.Event)                                      { b.events = append(b.events, e) }
func (b *captureEventBus) Subscribe(string, core.EventHandler) core.SubscriptionID { return 0 }
func (b *captureEventBus) Unsubscribe(string, core.SubscriptionID)                           {}

func TestPhase30_RemoteQBStopAndGetTorrent(t *testing.T) {
	stopStatus := http.StatusOK
	pauseStatus := http.StatusOK
	infoStatus := http.StatusOK
	infoBody := `[{"hash":"h1","name":"Ep1","progress":1,"size":100,"state":"uploading"}]`

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "test-sid"})
			_, _ = io.WriteString(w, "Ok.")
		case "/api/v2/torrents/stop":
			w.WriteHeader(stopStatus)
		case "/api/v2/torrents/pause":
			w.WriteHeader(pauseStatus)
		case "/api/v2/torrents/info":
			w.WriteHeader(infoStatus)
			if infoStatus == http.StatusOK {
				_, _ = io.WriteString(w, infoBody)
			}
		case "/api/v2/torrents/files":
			w.WriteHeader(http.StatusInternalServerError)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	cli, err := NewRemoteQBClient(srv.URL, "admin", "pass")
	if err != nil {
		t.Fatalf("NewRemoteQBClient failed: %v", err)
	}

	// StopTorrent v5 /stop 200
	if err := cli.StopTorrent(context.Background(), ""); err == nil {
		t.Fatalf("StopTorrent empty hash should fail")
	}
	if err := cli.StopTorrent(context.Background(), "h1"); err != nil {
		t.Fatalf("StopTorrent v5 failed: %v", err)
	}
	// v4 /pause fallback when /stop returns 404
	stopStatus = http.StatusNotFound
	pauseStatus = http.StatusOK
	if err := cli.StopTorrent(context.Background(), "h1"); err != nil {
		t.Fatalf("StopTorrent v4 fallback failed: %v", err)
	}
	// Both fail
	pauseStatus = http.StatusInternalServerError
	if err := cli.StopTorrent(context.Background(), "h1"); err == nil {
		t.Fatalf("StopTorrent both failing should error")
	}

	// GetTorrent
	if _, err := cli.GetTorrent(context.Background(), ""); err == nil {
		t.Fatalf("GetTorrent empty hash should fail")
	}
	if task, err := cli.GetTorrent(context.Background(), "h1"); err != nil || task.Hash != "h1" {
		t.Fatalf("GetTorrent ok failed: %+v err=%v", task, err)
	}
	infoBody = `[]`
	if _, err := cli.GetTorrent(context.Background(), "h1"); err == nil {
		t.Fatalf("GetTorrent empty list should fail")
	}
	infoStatus = http.StatusNoContent
	if _, err := cli.GetTorrent(context.Background(), "h1"); err == nil {
		t.Fatalf("GetTorrent 204 should fail")
	}
	if tasks, err := cli.ListTorrents(context.Background()); err != nil || len(tasks) != 0 {
		t.Fatalf("ListTorrents 204 expected empty slice: %v %v", tasks, err)
	}
	infoStatus = http.StatusInternalServerError
	if _, err := cli.GetTorrent(context.Background(), "h1"); err == nil {
		t.Fatalf("GetTorrent 500 should fail")
	}
	if _, err := cli.ListTorrents(context.Background()); err == nil {
		t.Fatalf("ListTorrents 500 should fail")
	}
	if _, err := cli.ListFiles(context.Background(), ""); err == nil {
		t.Fatalf("ListFiles empty hash should fail")
	}
	if _, err := cli.ListFiles(context.Background(), "h1"); err == nil {
		t.Fatalf("ListFiles 500 should fail")
	}
}

func openRelayPhase30DB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	if err := db.AutoMigrate(&database.Setting{}, &database.Subscription{}, &database.Episode{}, &database.RelayTask{}); err != nil {
		t.Fatalf("automigrate: %v", err)
	}
	return db
}

func TestPhase30_ManagerStateMachineBoundaries(t *testing.T) {
	db := openRelayPhase30DB(t)
	mgr := NewManager(db, nil, nil, nil)

	// Tick when disabled -> no-op
	mgr.Tick(context.Background())

	// CancelTask boundaries
	if _, err := mgr.CancelTask(context.Background(), 0); err == nil {
		t.Fatalf("CancelTask(0) should fail")
	}
	if _, err := mgr.CancelTask(context.Background(), 9999); err == nil {
		t.Fatalf("CancelTask(9999) should fail")
	}
	completed := database.RelayTask{LocalHash: "done1", TorrentName: "Done", State: StateCompleted}
	_ = db.Create(&completed).Error
	if _, err := mgr.CancelTask(context.Background(), completed.ID); err == nil {
		t.Fatalf("CancelTask on completed task should fail")
	}
	active := database.RelayTask{LocalHash: "act1", TorrentName: "Act", State: StateDetectedSlow}
	_ = db.Create(&active).Error
	cancelled, err := mgr.CancelTask(context.Background(), active.ID)
	if err != nil || cancelled.State != StateCancelled {
		t.Fatalf("CancelTask active unexpected: %+v err=%v", cancelled, err)
	}

	// RetryTask boundaries
	if _, err := mgr.RetryTask(context.Background(), 0); err == nil {
		t.Fatalf("RetryTask(0) should fail")
	}
	if _, err := mgr.RetryTask(context.Background(), 9999); err == nil {
		t.Fatalf("RetryTask(9999) should fail")
	}
	if _, err := mgr.RetryTask(context.Background(), completed.ID); err == nil {
		t.Fatalf("RetryTask on completed task should fail")
	}
	// RetryTask resets failed task
	failed := database.RelayTask{LocalHash: "fail1", TorrentName: "Fail", State: StateFailed}
	_ = db.Create(&failed).Error
	retried, err := mgr.RetryTask(context.Background(), failed.ID)
	if err != nil || retried.State != StateDetectedSlow {
		t.Fatalf("RetryTask failed task unexpected: %+v err=%v", retried, err)
	}
	// Additional adapter & types boundary coverage
	if _, err := NewTransferAdapter(Config{TransferMode: "unknown_mode"}); err == nil {
		t.Fatalf("NewTransferAdapter unknown mode should fail")
	}
	if _, err := NewHTTPPullAdapter(Config{}); err == nil {
		t.Fatalf("NewHTTPPullAdapter empty url should fail")
	}
	if _, err := NewWebDAVAdapter(Config{}); err == nil {
		t.Fatalf("NewWebDAVAdapter empty url should fail")
	}
	if IsActiveState(StateCompleted) || !IsActiveState(StateTransferring) {
		t.Fatalf("IsActiveState unexpected")
	}
	if tl := parseTimeline("{bad-json"); len(tl) != 0 {
		t.Fatalf("parseTimeline bad json expected empty, got %v", tl)
	}
	if enc := encodeTimeline(nil); enc != "[]" {
		t.Fatalf("encodeTimeline(nil) = %q, want []", enc)
	}

	// Manager ListTasks / UpdateConfig / TestConnectivity / SaveConfig(nil)
	if _, err := SaveConfig(nil, ConfigUpdate{}); err == nil {
		t.Fatalf("SaveConfig(nil) should fail")
	}
	if list, err := mgr.ListTasks(TaskListFilter{Status: StateCompleted, Limit: 10}); err != nil || len(list.Tasks) != 1 {
		t.Fatalf("ListTasks completed unexpected: len=%d err=%v", len(list.Tasks), err)
	}
	if _, err := mgr.UpdateConfig(ConfigUpdate{TransferMode: func(s string) *string { return &s }("invalid_mode")}); err == nil {
		t.Fatalf("UpdateConfig invalid mode should fail")
	}
	res := mgr.TestConnectivity(context.Background(), nil)
	if res.Success {
		t.Fatalf("TestConnectivity unconfigured should not be OK: %+v", res)
	}
	if err := moveFileAtomically(filepath.Join(t.TempDir(), "no-such-file"), filepath.Join(t.TempDir(), "dst")); err == nil {
		t.Fatalf("moveFileAtomically missing src should fail")
	}
}
