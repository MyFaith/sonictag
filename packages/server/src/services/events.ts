import { EventEmitter } from 'node:events';
import type { TaskProgressEvent } from '@sonictag/shared';

class EventHub extends EventEmitter {
  private recentEvents: TaskProgressEvent[] = [];

  emitProgress(event: Omit<TaskProgressEvent, 'timestamp'>): TaskProgressEvent {
    const full: TaskProgressEvent = {
      ...event,
      timestamp: new Date().toISOString(),
    };
    this.recentEvents.push(full);
    if (this.recentEvents.length > 100) {
      this.recentEvents.shift();
    }
    this.emit('progress', full);
    return full;
  }

  getRecentEvents(): TaskProgressEvent[] {
    return [...this.recentEvents];
  }
}

export const eventHub = new EventHub();
