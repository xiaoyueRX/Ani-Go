package mediasync

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
)

type stubBGMClient struct {
	hasToken   bool
	profile    metadata.BGMUserProfile
	httpStatus int
	err        error
}

func (s *stubBGMClient) HasUserToken() bool { return s.hasToken }
func (s *stubBGMClient) ValidateToken(ctx context.Context) (metadata.BGMUserProfile, int, error) {
	return s.profile, s.httpStatus, s.err
}
func (s *stubBGMClient) GetUserSubjectEpisodes(ctx context.Context, subjectID string) ([]metadata.BGMUserEpisode, error) {
	return nil, s.err
}
func (s *stubBGMClient) EnsureSubjectCollection(ctx context.Context, subjectID string, collectionType int) error {
	return s.err
}
func (s *stubBGMClient) UpdateEpisodeCollection(ctx context.Context, episodeID int, statusType int) error {
	return s.err
}

func TestCheckBGMToken_TransientVsAuthErrors(t *testing.T) {
	// 1. Unconfigured
	db := newTestDB(t)
	st := CheckBGMToken(context.Background(), db, &stubBGMClient{hasToken: false}, "manual")
	if st.Status != BGMTokenStatusUnconfigured || st.Configured {
		t.Fatalf("expected unconfigured, got %+v", st)
	}

	// 2. First check hits timeout -> must NOT falsely report expired
	db2 := newTestDB(t)
	st = CheckBGMToken(context.Background(), db2, &stubBGMClient{
		hasToken: true,
		err:      context.DeadlineExceeded,
	}, "scheduled")
	if st.Status == BGMTokenStatusExpired {
		t.Fatalf("first-time timeout must not mark token expired, got %+v", st)
	}
	if !strings.Contains(st.Message, "超时") {
		t.Fatalf("expected timeout message, got %q", st.Message)
	}

	// 3. First check hits 502/503 -> must NOT falsely report expired
	st = CheckBGMToken(context.Background(), db2, &stubBGMClient{
		hasToken:   true,
		httpStatus: http.StatusBadGateway,
		err:        errors.New("upstream 502"),
	}, "scheduled")
	if st.Status == BGMTokenStatusExpired {
		t.Fatalf("first-time 5xx must not mark token expired, got %+v", st)
	}
	if !strings.Contains(st.Message, "5xx") {
		t.Fatalf("expected 5xx message, got %q", st.Message)
	}

	// 4. Valid -> then 5xx preserves valid
	st = CheckBGMToken(context.Background(), db2, &stubBGMClient{
		hasToken:   true,
		httpStatus: http.StatusOK,
		profile:    metadata.BGMUserProfile{ID: 7, Username: "alice", Nickname: "Alice"},
	}, "manual")
	if st.Status != BGMTokenStatusValid {
		t.Fatalf("expected valid, got %+v", st)
	}
	st = CheckBGMToken(context.Background(), db2, &stubBGMClient{
		hasToken:   true,
		httpStatus: http.StatusServiceUnavailable,
		err:        errors.New("upstream 503"),
	}, "scheduled")
	if st.Status != BGMTokenStatusValid {
		t.Fatalf("expected previous valid status preserved on 503, got %+v", st)
	}

	// 5. 401 & 403 mark expired
	st = CheckBGMToken(context.Background(), db2, &stubBGMClient{
		hasToken:   true,
		httpStatus: http.StatusUnauthorized,
		err:        metadata.ErrBGMUnauthorized,
	}, "scheduled")
	if st.Status != BGMTokenStatusExpired || st.HTTPStatus != http.StatusUnauthorized {
		t.Fatalf("expected expired on 401, got %+v", st)
	}

	db3 := newTestDB(t)
	st = CheckBGMToken(context.Background(), db3, &stubBGMClient{
		hasToken:   true,
		httpStatus: http.StatusForbidden,
		err:        errors.New("forbidden"),
	}, "manual")
	if st.Status != BGMTokenStatusExpired || st.HTTPStatus != http.StatusForbidden {
		t.Fatalf("expected expired on 403, got %+v", st)
	}
}
