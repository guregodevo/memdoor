package archive

import "log/slog"

// The write queue. Archiving a turn costs a redaction pass and a SQLite
// transaction with its full-text index: 1.8 ms on top of a 4.7 ms save
// (issue #479, BenchmarkSaveArchive*). The archive is a second copy of the
// transcript, never a dependency of it, so a save hands its records to one
// writer and returns. Records are written in the order they were handed
// over. Search, Forget, Purge and Count wait for what is queued, so a search
// straight after a save finds it.
//
// What is still queued when the process is killed is not archived. The
// transcript has it; the archive is rebuilt by no one. Close writes the queue
// out first.

// queueDepth is how many saves may wait for the writer before a save waits
// too.
const queueDepth = 1024

type addJob struct {
	recs []TurnRecord
	done chan struct{} // closed when every job before this one is written
}

func (s *Store) startQueue() {
	s.queue = make(chan addJob, queueDepth)
	s.done = make(chan struct{})
	go func() {
		defer close(s.done)
		for job := range s.queue {
			if len(job.recs) > 0 {
				if _, err := s.Add(job.recs); err != nil {
					s.log.Warn("could not archive turns; the transcript is unaffected", slog.String("error", err.Error()))
				}
			}
			if job.done != nil {
				close(job.done)
			}
		}
	}()
}

// Enqueue archives recs off the caller's path. On a closed store it does
// nothing.
func (s *Store) Enqueue(recs []TurnRecord) {
	if s == nil || len(recs) == 0 {
		return
	}
	s.qmu.RLock()
	defer s.qmu.RUnlock()
	if s.closed {
		return
	}
	s.queue <- addJob{recs: recs}
}

// Flush returns once everything queued before the call is written.
func (s *Store) Flush() {
	if s == nil {
		return
	}
	s.qmu.RLock()
	if s.closed || s.queue == nil {
		s.qmu.RUnlock()
		return
	}
	done := make(chan struct{})
	s.queue <- addJob{done: done}
	s.qmu.RUnlock()
	<-done
}

func (s *Store) stopQueue() {
	s.qmu.Lock()
	if s.closed || s.queue == nil {
		s.qmu.Unlock()
		return
	}
	s.closed = true
	close(s.queue)
	s.qmu.Unlock()
	<-s.done
}
