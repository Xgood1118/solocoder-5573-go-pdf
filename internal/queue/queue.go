package queue

import (
	"context"
	"sync"
	"time"

	apperr "github.com/pdfmaster/pdfcore/internal/errors"
	"github.com/pdfmaster/pdfcore/internal/config"
	"github.com/pdfmaster/pdfcore/internal/logger"
	"github.com/pdfmaster/pdfcore/internal/utils"
)

type TaskStatus string

const (
	StatusPending    TaskStatus = "pending"
	StatusRunning    TaskStatus = "running"
	StatusCompleted  TaskStatus = "completed"
	StatusFailed     TaskStatus = "failed"
	StatusPaused     TaskStatus = "paused"
	StatusCancelled  TaskStatus = "cancelled"
)

type TaskType string

const (
	TypeGenerate     TaskType = "generate"
	TypeBatch        TaskType = "batch"
	TypeMerge        TaskType = "merge"
	TypeSplit        TaskType = "split"
	TypeCompress     TaskType = "compress"
	TypeWatermark    TaskType = "watermark"
	TypeEncrypt      TaskType = "encrypt"
	TypeDecrypt      TaskType = "decrypt"
	TypeOCR          TaskType = "ocr"
	TypeSign         TaskType = "sign"
	TypeExtract      TaskType = "extract"
)

type Task struct {
	ID          string                 `json:"id"`
	Type        TaskType               `json:"type"`
	Status      TaskStatus             `json:"status"`
	Payload     map[string]interface{} `json:"payload"`
	Priority    int                    `json:"priority"`
	UserID      string                 `json:"user_id"`
	UserIP      string                 `json:"user_ip"`
	Progress    float64                `json:"progress"`
	Message     string                 `json:"message,omitempty"`
	Result      map[string]interface{} `json:"result,omitempty"`
	Error       string                 `json:"error,omitempty"`
	RetryCount  int                    `json:"retry_count"`
	MaxRetry    int                    `json:"max_retry"`
	CreatedAt   time.Time              `json:"created_at"`
	StartedAt   *time.Time             `json:"started_at,omitempty"`
	CompletedAt *time.Time             `json:"completed_at,omitempty"`
	FailList    []int                  `json:"fail_list,omitempty"`
}

type Handler func(ctx context.Context, t *Task) (map[string]interface{}, error)

type Queue struct {
	cfg        config.QueueConfig
	mu         sync.Mutex
	tasks      map[string]*Task
	pending    chan *Task
	handlers   map[TaskType]Handler
	wg         sync.WaitGroup
	ctx        context.Context
	cancel     context.CancelFunc
	running    bool
}

func New(cfg config.QueueConfig) *Queue {
	ctx, cancel := context.WithCancel(context.Background())
	return &Queue{
		cfg:      cfg,
		tasks:    make(map[string]*Task),
		pending:  make(chan *Task, cfg.MaxSize),
		handlers: make(map[TaskType]Handler),
		ctx:      ctx,
		cancel:   cancel,
	}
}

func (q *Queue) RegisterHandler(t TaskType, h Handler) {
	q.handlers[t] = h
}

func (q *Queue) Submit(t *Task) (string, error) {
	q.mu.Lock()
	if len(q.pending) >= q.cfg.MaxSize {
		q.mu.Unlock()
		return "", apperr.QueueFull("task queue is full")
	}
	if t.ID == "" {
		t.ID = utils.RandomID()
	}
	t.Status = StatusPending
	t.CreatedAt = time.Now()
	if t.MaxRetry == 0 {
		t.MaxRetry = q.cfg.RetryCount
	}
	q.tasks[t.ID] = t
	q.mu.Unlock()
	select {
	case q.pending <- t:
		logger.Info("task submitted", map[string]interface{}{
			"task_id": t.ID,
			"type":    t.Type,
			"user_id": t.UserID,
		})
		return t.ID, nil
	default:
		q.mu.Lock()
		delete(q.tasks, t.ID)
		q.mu.Unlock()
		return "", apperr.QueueFull("task queue is full")
	}
}

func (q *Queue) Get(id string) (*Task, bool) {
	q.mu.Lock()
	defer q.mu.Unlock()
	t, ok := q.tasks[id]
	return t, ok
}

func (q *Queue) Cancel(id string) bool {
	q.mu.Lock()
	defer q.mu.Unlock()
	t, ok := q.tasks[id]
	if !ok {
		return false
	}
	if t.Status == StatusPending || t.Status == StatusPaused {
		t.Status = StatusCancelled
		now := time.Now()
		t.CompletedAt = &now
		return true
	}
	return false
}

func (q *Queue) List(status TaskStatus, userID string) []*Task {
	q.mu.Lock()
	defer q.mu.Unlock()
	out := make([]*Task, 0)
	for _, t := range q.tasks {
		if status != "" && t.Status != status {
			continue
		}
		if userID != "" && t.UserID != userID {
			continue
		}
		out = append(out, t)
	}
	return out
}

func (q *Queue) Start() {
	q.mu.Lock()
	if q.running {
		q.mu.Unlock()
		return
	}
	q.running = true
	q.mu.Unlock()
	for i := 0; i < q.cfg.WorkerCount; i++ {
		q.wg.Add(1)
		go q.worker(i)
	}
	logger.Info("queue started", map[string]interface{}{"workers": q.cfg.WorkerCount})
}

func (q *Queue) Stop() {
	q.cancel()
	q.wg.Wait()
}

func (q *Queue) worker(id int) {
	defer q.wg.Done()
	logger.Info("queue worker started", map[string]interface{}{"worker_id": id})
	for {
		select {
		case <-q.ctx.Done():
			return
		case t := <-q.pending:
			q.process(t)
		}
	}
}

func (q *Queue) process(t *Task) {
	handler, ok := q.handlers[t.Type]
	if !ok {
		q.failTask(t, "no handler registered for task type")
		return
	}
	q.mu.Lock()
	t.Status = StatusRunning
	now := time.Now()
	t.StartedAt = &now
	q.mu.Unlock()
	ctx, cancel := context.WithTimeout(q.ctx, 30*time.Minute)
	defer cancel()
	var result map[string]interface{}
	var err error
	for attempt := 0; attempt <= t.MaxRetry; attempt++ {
		result, err = handler(ctx, t)
		if err == nil {
			break
		}
		t.RetryCount = attempt + 1
		logger.Warn("task attempt failed", map[string]interface{}{
			"task_id": t.ID,
			"attempt": attempt + 1,
			"error":   err.Error(),
		})
		if attempt < t.MaxRetry {
			backoff := time.Duration(1<<uint(attempt)) * time.Second
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
			time.Sleep(backoff)
		}
	}
	if err != nil {
		q.failTask(t, err.Error())
		return
	}
	q.completeTask(t, result)
}

func (q *Queue) failTask(t *Task, errMsg string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	t.Status = StatusFailed
	t.Error = errMsg
	now := time.Now()
	t.CompletedAt = &now
	logger.Error("task failed", map[string]interface{}{
		"task_id": t.ID,
		"type":    t.Type,
		"error":   errMsg,
	})
}

func (q *Queue) completeTask(t *Task, result map[string]interface{}) {
	q.mu.Lock()
	defer q.mu.Unlock()
	t.Status = StatusCompleted
	t.Result = result
	t.Progress = 1.0
	now := time.Now()
	t.CompletedAt = &now
	logger.Info("task completed", map[string]interface{}{
		"task_id": t.ID,
		"type":    t.Type,
	})
}

func (q *Queue) UpdateProgress(id string, progress float64, msg string) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if t, ok := q.tasks[id]; ok {
		t.Progress = utils.ClampF(progress, 0, 1)
		t.Message = msg
	}
}
