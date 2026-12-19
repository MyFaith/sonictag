package events

import (
	"sync"
	"time"

	"github.com/MyFaith/sonictag/packages/server/internal/models"
)

type SseMessage struct {
	Event string
	Data  any
}

type EventHub struct {
	mu          sync.RWMutex
	subscribers map[chan SseMessage]struct{}
	activeTasks map[string]models.ActiveTaskState
}

func New() *EventHub {
	return &EventHub{
		subscribers: make(map[chan SseMessage]struct{}),
		activeTasks: make(map[string]models.ActiveTaskState),
	}
}

func (h *EventHub) Subscribe() (chan SseMessage, func()) {
	ch := make(chan SseMessage, 128)
	h.mu.Lock()
	h.subscribers[ch] = struct{}{}
	h.mu.Unlock()

	unsub := func() {
		h.mu.Lock()
		if _, ok := h.subscribers[ch]; ok {
			delete(h.subscribers, ch)
			close(ch)
		}
		h.mu.Unlock()
	}
	return ch, unsub
}

func (h *EventHub) broadcast(msg SseMessage) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for ch := range h.subscribers {
		select {
		case ch <- msg:
		default:
			// drop slow consumer message instead of blocking
		}
	}
}

func (h *EventHub) EmitProgress(event models.TaskProgressEvent) models.TaskProgressEvent {
	if event.Timestamp == "" {
		event.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	h.broadcast(SseMessage{Event: "progress", Data: event})
	return event
}

func (h *EventHub) listActiveLocked() []models.ActiveTaskState {
	out := make([]models.ActiveTaskState, 0, len(h.activeTasks))
	for _, t := range h.activeTasks {
		idsCopy := make([]string, len(t.TrackIDs))
		copy(idsCopy, t.TrackIDs)
		t.TrackIDs = idsCopy
		out = append(out, t)
	}
	return out
}

func (h *EventHub) ListActiveTasks() []models.ActiveTaskState {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.listActiveLocked()
}

func (h *EventHub) HasBatchTask(taskType string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, t := range h.activeTasks {
		if t.Scope == "batch" && (taskType == "" || t.TaskType == taskType) {
			return true
		}
	}
	return false
}

func (h *EventHub) IsTrackBusy(trackID string) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	for _, t := range h.activeTasks {
		for _, id := range t.TrackIDs {
			if id == trackID {
				return true
			}
		}
	}
	return false
}

func (h *EventHub) StartTask(
	taskID, taskType, scope string,
	trackIDs []string,
	current, total int,
	message string,
) models.ActiveTaskState {
	idsCopy := make([]string, len(trackIDs))
	copy(idsCopy, trackIDs)
	state := models.ActiveTaskState{
		TaskID:    taskID,
		TaskType:  taskType,
		Scope:     scope,
		TrackIDs:  idsCopy,
		Current:   current,
		Total:     total,
		Message:   message,
		StartedAt: time.Now().UTC().Format(time.RFC3339Nano),
	}
	h.mu.Lock()
	h.activeTasks[taskID] = state
	snapshot := h.listActiveLocked()
	h.mu.Unlock()
	h.broadcast(SseMessage{Event: "active-tasks", Data: snapshot})
	return state
}

func (h *EventHub) UpdateTask(taskID string, current, total int, message string) {
	h.mu.Lock()
	existing, ok := h.activeTasks[taskID]
	var snapshot []models.ActiveTaskState
	if ok {
		existing.Current = current
		existing.Total = total
		existing.Message = message
		h.activeTasks[taskID] = existing
		snapshot = h.listActiveLocked()
	}
	h.mu.Unlock()
	if ok {
		h.broadcast(SseMessage{Event: "active-tasks", Data: snapshot})
	}
}

func (h *EventHub) FinishTask(taskID string) {
	h.mu.Lock()
	_, ok := h.activeTasks[taskID]
	var snapshot []models.ActiveTaskState
	if ok {
		delete(h.activeTasks, taskID)
		snapshot = h.listActiveLocked()
	}
	h.mu.Unlock()
	if ok {
		h.broadcast(SseMessage{Event: "active-tasks", Data: snapshot})
	}
}
