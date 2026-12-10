import type { ActiveTaskState } from '@sonictag/shared';
import { eventHub } from './events.js';

class ActiveTaskRegistry {
  private tasks = new Map<string, ActiveTaskState>();

  list(): ActiveTaskState[] {
    return [...this.tasks.values()];
  }

  hasBatchTask(type?: ActiveTaskState['type']): boolean {
    for (const t of this.tasks.values()) {
      if (t.scope === 'batch' && (!type || t.type === type)) {
        return true;
      }
    }
    return false;
  }

  isTrackBusy(trackId: string): boolean {
    for (const t of this.tasks.values()) {
      if (t.trackIds.includes(trackId)) {
        return true;
      }
    }
    return false;
  }

  start(task: Omit<ActiveTaskState, 'startedAt'>): ActiveTaskState {
    const full: ActiveTaskState = {
      ...task,
      startedAt: new Date().toISOString(),
    };
    this.tasks.set(full.taskId, full);
    eventHub.emit('active-tasks', this.list());
    return full;
  }

  update(
    taskId: string,
    patch: Partial<Pick<ActiveTaskState, 'current' | 'total' | 'message' | 'trackIds'>>
  ): void {
    const existing = this.tasks.get(taskId);
    if (!existing) return;
    Object.assign(existing, patch);
    eventHub.emit('active-tasks', this.list());
  }

  finish(taskId: string): void {
    if (this.tasks.delete(taskId)) {
      eventHub.emit('active-tasks', this.list());
    }
  }
}

export const activeTasks = new ActiveTaskRegistry();
