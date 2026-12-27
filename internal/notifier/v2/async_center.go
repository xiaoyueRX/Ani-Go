package v2

import (
	"bytes"
	"context"
	"fmt"
	"log"
	"math/rand"
	"sync"
	"text/template"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
)

// --- 基础数据结构 ---

// NotificationJob 定义了一个通知任务
type NotificationJob struct {
	ID         string                 `json:"id"`
	Title      string                 `json:"title"`
	Content    string                 `json:"content"`      // 原始内容
	TemplateID string                 `json:"template_id"`  // 选用的模板
	Params     map[string]interface{} `json:"params"`       // 模板参数
	Target     string                 `json:"target"`       // 特定目标渠道，为空则全频道
	
	RetryLimit int                    `json:"retry_limit"`  // 最大重试次数
	RetryCount int                    `json:"retry_count"`  // 当前已重试次数
	LastError  error                  `json:"-"`
	NextRunAt  time.Time              `json:"-"`
}

// DLQStore 死信队列存储接口，允许持久化失败消息
type DLQStore interface {
	Store(job *NotificationJob) error
}

// DefaultDLQ 默认死信处理器（仅打日志）
type DefaultDLQ struct{}
func (d *DefaultDLQ) Store(job *NotificationJob) error {
	log.Printf("💀 [DLQ] 永久失败任务: ID=%s, Title=%s, Error=%v", job.ID, job.Title, job.LastError)
	return nil
}

// --- 核心调度器 ---

// AsyncCenter 高级异步通知中心
type AsyncCenter struct {
	notifiers map[string]core.Notifier
	templates map[string]*template.Template

	jobQueue  chan *NotificationJob
	retryChan chan *NotificationJob
	dlq       DLQStore

	workerCnt int
	wg        sync.WaitGroup
	retryWg   sync.WaitGroup
	ctx       context.Context
	cancel    context.CancelFunc

	stateMu  sync.RWMutex
	stopCh   chan struct{}
	stopOnce sync.Once
	stopped  bool

	mu sync.RWMutex
}

// NewAsyncCenter 创建新的通知中心
func NewAsyncCenter(workerCount int, dlq DLQStore) *AsyncCenter {
	if dlq == nil {
		dlq = &DefaultDLQ{}
	}
	return &AsyncCenter{
		notifiers: make(map[string]core.Notifier),
		templates: make(map[string]*template.Template),
		jobQueue:  make(chan *NotificationJob, 1000),
		retryChan: make(chan *NotificationJob, 500),
		dlq:       dlq,
		workerCnt: workerCount,
		stopCh:    make(chan struct{}),
	}
}

// RegisterNotifier 注册发送通道
func (ac *AsyncCenter) RegisterNotifier(n core.Notifier) {
	ac.mu.Lock()
	defer ac.mu.Unlock()
	ac.notifiers[n.Name()] = n
}

// RegisterTemplate 注册消息模板
func (ac *AsyncCenter) RegisterTemplate(id, tplStr string) error {
	t, err := template.New(id).Parse(tplStr)
	if err != nil {
		return err
	}
	ac.mu.Lock()
	ac.templates[id] = t
	ac.mu.Unlock()
	return nil
}

// Start 启动后台处理引擎
func (ac *AsyncCenter) Start(ctx context.Context) {
	ac.ctx, ac.cancel = context.WithCancel(ctx)

	// 启动工作线程池
	for i := 0; i < ac.workerCnt; i++ {
		ac.wg.Add(1)
		go ac.worker(i)
	}

	// 启动重试调度
	ac.retryWg.Add(1)
	go ac.retryLoop()

	log.Printf("📡 异步通知中心已就绪 (Workers: %d)", ac.workerCnt)
}

// Stop 优雅停机：先停止新任务与重试入队，再排空 jobQueue，最后取消 context
func (ac *AsyncCenter) Stop() {
	ac.stopOnce.Do(func() {
		ac.stateMu.Lock()
		ac.stopped = true
		close(ac.stopCh)
		ac.stateMu.Unlock()

		// 先等待重试调度循环退出，保证不再向 jobQueue 投递
		ac.retryWg.Wait()

		// 安全关闭主队列，等待所有 worker 排空已完成入队的任务
		close(ac.jobQueue)
		ac.wg.Wait()

		if ac.cancel != nil {
			ac.cancel()
		}
		log.Println("🔌 异步通知中心已安全关闭")
	})
}

// Submit 提交通知任务
func (ac *AsyncCenter) Submit(job *NotificationJob) {
	if job == nil {
		return
	}
	if job.RetryLimit <= 0 {
		job.RetryLimit = 3 // 默认重试3次
	}

	ac.stateMu.RLock()
	defer ac.stateMu.RUnlock()
	if ac.stopped {
		log.Printf("⚠️  通知中心已关闭，忽略任务: %s", job.Title)
		return
	}

	select {
	case ac.jobQueue <- job:
	default:
		log.Printf("⚠️  通知中心队列溢出，丢弃任务: %s", job.Title)
	}
}

// --- 内部逻辑 ---

func (ac *AsyncCenter) worker(id int) {
	defer ac.wg.Done()
	for job := range ac.jobQueue {
		ac.processJob(job)
	}
}

func (ac *AsyncCenter) processJob(job *NotificationJob) {
	// 1. 处理模板渲染
	content := job.Content
	if job.TemplateID != "" {
		ac.mu.RLock()
		tpl, ok := ac.templates[job.TemplateID]
		ac.mu.RUnlock()
		if ok {
			var buf bytes.Buffer
			if err := tpl.Execute(&buf, job.Params); err == nil {
				content = buf.String()
			} else {
				log.Printf("❌ 模板执行失败: %v", err)
			}
		}
	}

	// 2. 路由分发
	ac.mu.RLock()
	var targets []core.Notifier
	if job.Target != "" {
		if n, ok := ac.notifiers[job.Target]; ok {
			targets = append(targets, n)
		}
	} else {
		for _, n := range ac.notifiers {
			targets = append(targets, n)
		}
	}
	ac.mu.RUnlock()

	// 3. 执行并行分发
	var swg sync.WaitGroup
	for _, n := range targets {
		swg.Add(1)
		go func(notifier core.Notifier) {
			defer swg.Done()
			
			// 设置单次发送的超时
			ctx, cancel := context.WithTimeout(ac.ctx, 15*time.Second)
			defer cancel()
			
			err := notifier.Send(ctx, job.Title, content)
			if err != nil {
				ac.handleFailure(notifier.Name(), job, err)
			}
		}(n)
	}
	swg.Wait()
}

const maxRetryBackoffSeconds = 300 // 指数退避上限 5 分钟

func computeRetryBackoff(retryCount int) time.Duration {
	if retryCount < 0 {
		retryCount = 0
	}
	if retryCount > 9 {
		retryCount = 9
	}
	backoff := 1 << uint(retryCount)
	if backoff > maxRetryBackoffSeconds {
		backoff = maxRetryBackoffSeconds
	}
	return time.Duration(backoff)*time.Second + time.Duration(rand.Intn(1000))*time.Millisecond
}

func (ac *AsyncCenter) handleFailure(channel string, job *NotificationJob, err error) {
	log.Printf("❌ [%s] 发送失败: %v (重试 %d/%d)", channel, err, job.RetryCount, job.RetryLimit)

	if job.RetryCount >= job.RetryLimit {
		dlqJob := *job
		dlqJob.Target = channel
		dlqJob.LastError = fmt.Errorf("[%s] %w", channel, err)
		_ = ac.dlq.Store(&dlqJob)
		return
	}

	// 复制任务，专门为该失败渠道进行独立重试
	retryJob := *job
	retryJob.RetryCount++
	retryJob.Target = channel
	retryJob.LastError = err

	// 指数退避策略（带上限）+ 抖动 (Jitter)
	retryJob.NextRunAt = time.Now().Add(computeRetryBackoff(retryJob.RetryCount))

	select {
	case ac.retryChan <- &retryJob:
	default:
		log.Printf("⚠️  通知重试队列已满，转移至死信队列: %s", retryJob.Title)
		_ = ac.dlq.Store(&retryJob)
	}
}

func (ac *AsyncCenter) retryLoop() {
	defer ac.retryWg.Done()
	ticker := time.NewTicker(1 * time.Second)
	defer ticker.Stop()

	var waitingJobs []*NotificationJob
	var mu sync.Mutex
	var recvWg sync.WaitGroup

	// 后台接收重试任务
	recvWg.Add(1)
	go func() {
		defer recvWg.Done()
		for {
			select {
			case <-ac.stopCh:
				return
			case <-ac.ctx.Done():
				return
			case j := <-ac.retryChan:
				mu.Lock()
				waitingJobs = append(waitingJobs, j)
				mu.Unlock()
			}
		}
	}()

	for {
		select {
		case <-ac.stopCh:
			recvWg.Wait()
			return
		case <-ac.ctx.Done():
			recvWg.Wait()
			return
		case <-ticker.C:
			ac.stateMu.RLock()
			if ac.stopped {
				ac.stateMu.RUnlock()
				recvWg.Wait()
				return
			}
			mu.Lock()
			now := time.Now()
			var stillWaiting []*NotificationJob
			for _, j := range waitingJobs {
				if now.After(j.NextRunAt) {
					// 重新加入主队列（持有 stateMu.RLock，保证不会在 Stop close(jobQueue) 后写入）
					select {
					case ac.jobQueue <- j:
					default:
						stillWaiting = append(stillWaiting, j)
					}
				} else {
					stillWaiting = append(stillWaiting, j)
				}
			}
			waitingJobs = stillWaiting
			mu.Unlock()
			ac.stateMu.RUnlock()
		}
	}
}
