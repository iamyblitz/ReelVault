package jobs

import (
	"context"
	"log"
	"sync"
	"time"

	"reelvault/internal/domain"
	"reelvault/internal/service"
	"reelvault/internal/store"
)

type Runner struct {
	pollInterval time.Duration
	concurrency  int
	store        *store.PostgresStore
	service      *service.Service
}

func NewRunner(pollInterval time.Duration, concurrency int, store *store.PostgresStore, service *service.Service) *Runner {
	if concurrency < 1 {
		concurrency = 1
	}
	return &Runner{
		pollInterval: pollInterval,
		concurrency:  concurrency,
		store:        store,
		service:      service,
	}
}

func (r *Runner) Run(ctx context.Context) {
	var wg sync.WaitGroup
	for workerIndex := 0; workerIndex < r.concurrency; workerIndex++ {
		wg.Add(1)
		go func(workerID int) {
			defer wg.Done()
			r.runWorker(ctx, workerID)
		}(workerIndex + 1)
	}
	<-ctx.Done()
	wg.Wait()
}

func (r *Runner) runWorker(ctx context.Context, workerID int) {
	ticker := time.NewTicker(r.pollInterval)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			return
		default:
		}

		job, err := r.store.AcquirePendingJob(ctx)
		if err != nil {
			log.Printf("worker %d acquire job: %v", workerID, err)
		} else if job != nil {
			r.handleJob(ctx, workerID, *job)
			continue
		}

		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (r *Runner) handleJob(ctx context.Context, workerID int, job domain.Job) {
	log.Printf("worker %d processing job %s (%s)", workerID, job.ID, job.Kind)
	if err := r.service.ProcessJob(ctx, job); err != nil {
		backoff := time.Duration(job.Attempts*job.Attempts) * 15 * time.Second
		if backoff <= 0 {
			backoff = 15 * time.Second
		}
		if scheduleErr := r.store.RescheduleJob(ctx, job, err, backoff); scheduleErr != nil {
			log.Printf("worker %d reschedule job %s: %v", workerID, job.ID, scheduleErr)
		}
		log.Printf("worker %d job %s failed: %v", workerID, job.ID, err)
		return
	}
	if err := r.store.CompleteJob(ctx, job.ID); err != nil {
		log.Printf("worker %d complete job %s: %v", workerID, job.ID, err)
		return
	}
	log.Printf("worker %d completed job %s", workerID, job.ID)
}
