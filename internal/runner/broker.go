package runner

import (
	"sync"
	"time"

	"github.com/lihaozhe013/baton/internal/model"
)

// Event is one item sent to an SSE subscriber.
type Event struct {
	Type     string `json:"-"`
	Stream   string `json:"stream,omitempty"`
	Data     string `json:"data,omitempty"`
	RunID    int64  `json:"run_id,omitempty"`
	Status   string `json:"status,omitempty"`
	ExitCode *int   `json:"exit_code,omitempty"`
	Error    string `json:"error,omitempty"`
}

type logChunk struct {
	stream string
	data   string
}

type streamState struct {
	mu          sync.Mutex
	chunks      []logChunk
	subscribers map[chan Event]struct{}
	done        bool
	end         Event
}

// Broker fans out live run output to SSE subscribers and retains recent run
// buffers briefly so subscribers that connect mid-run see earlier output.
type Broker struct {
	mu   sync.Mutex
	runs map[int64]*streamState
}

// NewBroker creates an empty run event broker.
func NewBroker() *Broker {
	return &Broker{runs: make(map[int64]*streamState)}
}

// Register initializes a stream for a run.
func (b *Broker) Register(runID int64) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.runs[runID] = &streamState{
		subscribers: make(map[chan Event]struct{}),
	}
}

// Publish appends a log chunk and broadcasts it to current subscribers. Slow
// subscribers drop chunks rather than blocking the agent process.
func (b *Broker) Publish(runID int64, stream, data string) {
	if data == "" {
		return
	}
	b.mu.Lock()
	st := b.runs[runID]
	b.mu.Unlock()
	if st == nil {
		return
	}

	st.mu.Lock()
	defer st.mu.Unlock()
	if st.done {
		return
	}
	st.chunks = append(st.chunks, logChunk{stream: stream, data: data})
	ev := Event{Type: "log", Stream: stream, Data: data}
	for ch := range st.subscribers {
		select {
		case ch <- ev:
		default:
		}
	}
}

// Finish marks a run stream complete and notifies subscribers with an end
// event. The state is retained briefly for late subscribers.
func (b *Broker) Finish(runID int64, status model.RunStatus, exitCode *int, errMsg string) {
	b.mu.Lock()
	st := b.runs[runID]
	b.mu.Unlock()
	if st == nil {
		return
	}

	st.mu.Lock()
	if st.done {
		st.mu.Unlock()
		return
	}
	st.done = true
	st.end = Event{
		Type:     "end",
		RunID:    runID,
		Status:   string(status),
		ExitCode: exitCode,
		Error:    errMsg,
	}
	for ch := range st.subscribers {
		select {
		case ch <- st.end:
		default:
		}
	}
	st.mu.Unlock()

	time.AfterFunc(2*time.Minute, func() {
		b.mu.Lock()
		defer b.mu.Unlock()
		if current, ok := b.runs[runID]; ok && current == st {
			current.mu.Lock()
			done := current.done
			current.mu.Unlock()
			if done {
				delete(b.runs, runID)
			}
		}
	})
}

// Subscription is a snapshot plus live stream of run events.
type Subscription struct {
	Snapshot []Event
	Events   <-chan Event
	Done     bool
	close    func()
}

// Close detaches the subscription from future broadcasts.
func (s *Subscription) Close() {
	if s != nil && s.close != nil {
		s.close()
		s.close = nil
	}
}

// Subscribe attaches to a live run stream, or replays a recently completed
// stream from memory. It returns false when the broker no longer tracks the
// run.
func (b *Broker) Subscribe(runID int64) (*Subscription, bool) {
	b.mu.Lock()
	st := b.runs[runID]
	b.mu.Unlock()
	if st == nil {
		return nil, false
	}

	st.mu.Lock()
	defer st.mu.Unlock()

	snapshot := make([]Event, 0, len(st.chunks)+1)
	for _, chunk := range st.chunks {
		snapshot = append(snapshot, Event{Type: "log", Stream: chunk.stream, Data: chunk.data})
	}
	if st.done {
		snapshot = append(snapshot, st.end)
		return &Subscription{Snapshot: snapshot, Done: true}, true
	}

	ch := make(chan Event, 512)
	st.subscribers[ch] = struct{}{}
	sub := &Subscription{
		Snapshot: snapshot,
		Events:   ch,
		close: func() {
			st.mu.Lock()
			defer st.mu.Unlock()
			if _, ok := st.subscribers[ch]; ok {
				delete(st.subscribers, ch)
				close(ch)
			}
		},
	}
	return sub, true
}
