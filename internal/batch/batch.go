package batch

import (
	"context"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	apperr "github.com/pdfmaster/pdfcore/internal/errors"
	"github.com/pdfmaster/pdfcore/internal/logger"
	"github.com/pdfmaster/pdfcore/internal/queue"
	"github.com/pdfmaster/pdfcore/internal/utils"
)

type BatchItem struct {
	ID     string                 `json:"id"`
	Index  int                    `json:"index"`
	Data   map[string]interface{} `json:"data"`
	Status queue.TaskStatus       `json:"status"`
	Output []byte                 `json:"-"`
	OutputPath string             `json:"output_path,omitempty"`
	Error  string                 `json:"error,omitempty"`
	RetryCount int                `json:"retry_count"`
}

type BatchOptions struct {
	Concurrency      int
	RetryCount       int
	EnableCheckpoint bool
	CheckpointDir    string
	ResumeBatchID    string
	OutputDir        string
	OutputFormat     string
	OutputNameTemplate string
	MaxFailRate      float64
	OnProgress       func(processed, total int, item *BatchItem)
}

type BatchTask struct {
	ID           string
	TemplateID   string
	Items        []BatchItem
	Options      BatchOptions
	Total        int
	Processed    int64
	Succeeded    int64
	Failed       int64
	StartTime    time.Time
	EndTime      *time.Time
	Status       queue.TaskStatus
	OutputZip    string
	MergedOutput string
	OnGenerate   func(item map[string]interface{}) ([]byte, error)
	mu           sync.Mutex
}

type Manager struct {
	tasks map[string]*BatchTask
	mu    sync.RWMutex
	queue *queue.Queue
}

func NewManager(q *queue.Queue) *Manager {
	return &Manager{
		tasks: make(map[string]*BatchTask),
		queue: q,
	}
}

func (m *Manager) Create(templateID string, items []map[string]interface{}, opts BatchOptions) (*BatchTask, error) {
	if len(items) == 0 {
		return nil, apperr.InvalidParams("empty items")
	}
	if opts.Concurrency <= 0 {
		opts.Concurrency = 4
	}
	if opts.RetryCount <= 0 {
		opts.RetryCount = 3
	}
	if opts.MaxFailRate == 0 {
		opts.MaxFailRate = 0.3
	}
	task := &BatchTask{
		ID:         utils.RandomID(),
		TemplateID: templateID,
		Options:    opts,
		Total:      len(items),
		Status:     queue.StatusPending,
		StartTime:  time.Now(),
	}
	task.Items = make([]BatchItem, len(items))
	for i, data := range items {
		task.Items[i] = BatchItem{
			ID:    fmt.Sprintf("%s_%05d", task.ID, i),
			Index: i,
			Data:  data,
			Status: queue.StatusPending,
		}
	}
	if opts.EnableCheckpoint && opts.ResumeBatchID != "" {
		if err := task.loadCheckpoint(opts.ResumeBatchID); err != nil {
			logger.Warn("checkpoint load failed", map[string]interface{}{"err": err})
		}
	}
	m.mu.Lock()
	m.tasks[task.ID] = task
	m.mu.Unlock()
	return task, nil
}

func (t *BatchTask) loadCheckpoint(id string) error {
	dir := t.Options.CheckpointDir
	if dir == "" {
		dir = "./data/checkpoints"
	}
	path := filepath.Join(dir, id+".json")
	b, err := ioutil.ReadFile(path)
	if err != nil {
		return err
	}
	var saved struct {
		Items []BatchItem
	}
	if err := json.Unmarshal(b, &saved); err != nil {
		return err
	}
	for _, s := range saved.Items {
		if s.Index < len(t.Items) {
			if s.Status == queue.StatusCompleted || s.Status == queue.StatusFailed {
				t.Items[s.Index] = s
			}
		}
	}
	return nil
}

func (t *BatchTask) saveCheckpoint() error {
	if !t.Options.EnableCheckpoint {
		return nil
	}
	dir := t.Options.CheckpointDir
	if dir == "" {
		dir = "./data/checkpoints"
	}
	if err := utils.EnsureDir(dir); err != nil {
		return err
	}
	b, err := json.Marshal(struct {
		ID    string      `json:"id"`
		Items []BatchItem `json:"items"`
	}{t.ID, t.Items})
	if err != nil {
		return err
	}
	return ioutil.WriteFile(filepath.Join(dir, t.ID+".json"), b, 0644)
}

func (m *Manager) Run(ctx context.Context, taskID string, generateFn func(map[string]interface{}) ([]byte, error)) error {
	m.mu.RLock()
	task, ok := m.tasks[taskID]
	m.mu.RUnlock()
	if !ok {
		return apperr.NotFound("batch task not found")
	}
	task.mu.Lock()
	task.Status = queue.StatusRunning
	task.OnGenerate = generateFn
	task.mu.Unlock()
	sem := make(chan struct{}, task.Options.Concurrency)
	var wg sync.WaitGroup
	for i := range task.Items {
		item := &task.Items[i]
		if item.Status == queue.StatusCompleted {
			atomic.AddInt64(&task.Processed, 1)
			atomic.AddInt64(&task.Succeeded, 1)
			continue
		}
		wg.Add(1)
		sem <- struct{}{}
		go func(it *BatchItem) {
			defer wg.Done()
			defer func() { <-sem }()
			if err := ctx.Err(); err != nil {
				return
			}
			m.processItem(ctx, task, it)
		}(item)
	}
	wg.Wait()
	task.mu.Lock()
	defer task.mu.Unlock()
	now := time.Now()
	task.EndTime = &now
	failRate := float64(task.Failed) / float64(task.Total)
	if task.Failed == 0 {
		task.Status = queue.StatusCompleted
	} else if failRate > task.Options.MaxFailRate {
		task.Status = queue.StatusFailed
	} else {
		task.Status = queue.StatusCompleted
	}
	logger.Info("batch completed", map[string]interface{}{
		"task_id":   taskID,
		"total":     task.Total,
		"succeeded": task.Succeeded,
		"failed":    task.Failed,
		"duration":  now.Sub(task.StartTime).String(),
	})
	return nil
}

func (m *Manager) processItem(ctx context.Context, task *BatchTask, item *BatchItem) {
	task.mu.Lock()
	item.Status = queue.StatusRunning
	task.mu.Unlock()
	var output []byte
	var err error
	for attempt := 0; attempt <= task.Options.RetryCount; attempt++ {
		item.RetryCount = attempt
		output, err = task.OnGenerate(item.Data)
		if err == nil {
			break
		}
		if attempt < task.Options.RetryCount {
			backoff := time.Duration(1<<uint(attempt)) * time.Second
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(backoff):
			}
		}
	}
	task.mu.Lock()
	defer task.mu.Unlock()
	if err != nil {
		item.Status = queue.StatusFailed
		item.Error = err.Error()
		atomic.AddInt64(&task.Failed, 1)
	} else {
		item.Status = queue.StatusCompleted
		item.Output = output
		atomic.AddInt64(&task.Succeeded, 1)
		if task.Options.OutputDir != "" {
			if err := saveItemOutput(task, item); err != nil {
				logger.Warn("save output failed", map[string]interface{}{"err": err})
			}
		}
	}
	atomic.AddInt64(&task.Processed, 1)
	if task.Options.OnProgress != nil {
		p := int(atomic.LoadInt64(&task.Processed))
		task.Options.OnProgress(p, task.Total, item)
	}
	task.saveCheckpoint()
}

func saveItemOutput(task *BatchTask, item *BatchItem) error {
	dir := task.Options.OutputDir
	if err := utils.EnsureDir(dir); err != nil {
		return err
	}
	name := fmt.Sprintf("%05d", item.Index)
	if task.Options.OutputNameTemplate != "" {
		tmpl := task.Options.OutputNameTemplate
		for k, v := range item.Data {
			tmpl = stringsReplaceAll(tmpl, "{"+k+"}", fmt.Sprintf("%v", v))
		}
		name = tmpl
	}
	ext := task.Options.OutputFormat
	if ext == "" {
		ext = "pdf"
	}
	path := filepath.Join(dir, utils.SanitizeFilename(name)+"."+ext)
	if err := ioutil.WriteFile(path, item.Output, 0644); err != nil {
		return err
	}
	item.OutputPath = path
	return nil
}

func stringsReplaceAll(s, old, new string) string {
	for strings.Contains(s, old) {
		s = stringsReplace(s, old, new)
	}
	return s
}

func stringsReplace(s, old, new string) string {
	idx := stringsIndex(s, old)
	if idx < 0 {
		return s
	}
	return s[:idx] + new + s[idx+len(old):]
}

func stringsIndex(s, sub string) int {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return i
		}
	}
	return -1
}

func (m *Manager) Get(id string) (*BatchTask, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	t, ok := m.tasks[id]
	return t, ok
}

func (m *Manager) GetProgress(id string) (float64, int, int, int) {
	m.mu.RLock()
	task, ok := m.tasks[id]
	m.mu.RUnlock()
	if !ok {
		return 0, 0, 0, 0
	}
	processed := int(atomic.LoadInt64(&task.Processed))
	succeeded := int(atomic.LoadInt64(&task.Succeeded))
	failed := int(atomic.LoadInt64(&task.Failed))
	var progress float64
	if task.Total > 0 {
		progress = float64(processed) / float64(task.Total)
	}
	return progress, processed, succeeded, failed
}

func (m *Manager) CollectOutputs(id string) ([][]byte, error) {
	m.mu.RLock()
	task, ok := m.tasks[id]
	m.mu.RUnlock()
	if !ok {
		return nil, apperr.NotFound("batch task not found")
	}
	result := make([][]byte, 0)
	for _, it := range task.Items {
		if it.Status == queue.StatusCompleted {
			if len(it.Output) > 0 {
				result = append(result, it.Output)
			} else if it.OutputPath != "" && utils.FileExists(it.OutputPath) {
				b, err := ioutil.ReadFile(it.OutputPath)
				if err == nil {
					result = append(result, b)
				}
			}
		}
	}
	return result, nil
}

func (m *Manager) List(userID string) []*BatchTask {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]*BatchTask, 0, len(m.tasks))
	for _, t := range m.tasks {
		out = append(out, t)
	}
	return out
}

func (m *Manager) Cancel(id string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.tasks[id]
	if !ok {
		return false
	}
	if t.Status == queue.StatusPending || t.Status == queue.StatusRunning {
		t.Status = queue.StatusCancelled
		now := time.Now()
		t.EndTime = &now
		return true
	}
	return false
}

func (m *Manager) GetFailedItems(id string) []int {
	m.mu.RLock()
	task, ok := m.tasks[id]
	m.mu.RUnlock()
	if !ok {
		return nil
	}
	result := make([]int, 0)
	for _, it := range task.Items {
		if it.Status == queue.StatusFailed {
			result = append(result, it.Index)
		}
	}
	return result
}

func (m *Manager) RetryFailed(ctx context.Context, id string, generateFn func(map[string]interface{}) ([]byte, error)) error {
	m.mu.RLock()
	task, ok := m.tasks[id]
	m.mu.RUnlock()
	if !ok {
		return apperr.NotFound("batch task not found")
	}
	failed := make([]*BatchItem, 0)
	for i := range task.Items {
		if task.Items[i].Status == queue.StatusFailed {
			failed = append(failed, &task.Items[i])
		}
	}
	if len(failed) == 0 {
		return nil
	}
	sem := make(chan struct{}, task.Options.Concurrency)
	var wg sync.WaitGroup
	for _, item := range failed {
		wg.Add(1)
		sem <- struct{}{}
		go func(it *BatchItem) {
			defer wg.Done()
			defer func() { <-sem }()
			m.processItem(ctx, task, it)
		}(item)
	}
	wg.Wait()
	return nil
}

func (t *BatchTask) Elapsed() time.Duration {
	if t.EndTime != nil {
		return t.EndTime.Sub(t.StartTime)
	}
	return time.Since(t.StartTime)
}

func (t *BatchTask) ETA() time.Duration {
	processed := atomic.LoadInt64(&t.Processed)
	if processed == 0 {
		return 0
	}
	elapsed := t.Elapsed()
	perItem := elapsed / time.Duration(processed)
	remaining := int64(t.Total) - processed
	return perItem * time.Duration(remaining)
}
