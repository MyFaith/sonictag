import type {
  ActiveTaskState,
  AiSettings,
  AppSettings,
  AuditTrackItem,
  AuthStatus,
  AutomationRuntimeStatus,
  DirectoryEntry,
  EnvironmentInfo,
  LibraryStats,
  RenderedTargetPath,
  ScraperSourceId,
  TaskHistoryItem,
  TaskProgressEvent,
  TrackMetadata,
  TrackRecord,
  TrackStatus,
} from '@sonictag/shared';

type UnauthorizedHandler = (code: 'UNAUTHORIZED' | 'PASSWORD_SETUP_REQUIRED') => void;
let onUnauthorizedHandler: UnauthorizedHandler | null = null;

export function setUnauthorizedHandler(handler: UnauthorizedHandler | null) {
  onUnauthorizedHandler = handler;
}

async function request<T>(url: string, init?: RequestInit): Promise<T> {
  const headers: Record<string, string> = {};
  if (init?.body !== undefined) {
    headers['Content-Type'] = 'application/json';
  }
  const res = await fetch(url, {
    credentials: 'same-origin',
    ...init,
    headers: {
      ...headers,
      ...(init?.headers || {}),
    },
  });
  const data = await res.json().catch(() => ({}));
  if (!res.ok) {
    const errObj = data as { error?: string; message?: string; code?: string };
    if (!url.startsWith('/api/auth/')) {
      if (res.status === 401) {
        onUnauthorizedHandler?.('UNAUTHORIZED');
      } else if (res.status === 403 && errObj.code === 'PASSWORD_SETUP_REQUIRED') {
        onUnauthorizedHandler?.('PASSWORD_SETUP_REQUIRED');
      }
    }
    throw new Error(errObj.message || errObj.error || `请求失败 (${res.status})`);
  }
  return data as T;
}

export const api = {
  getTracks(params?: {
    status?: TrackStatus | 'all';
    search?: string;
    source?: ScraperSourceId | 'all';
  }) {
    const qs = new URLSearchParams();
    if (params?.status && params.status !== 'all') qs.set('status', params.status);
    if (params?.search) qs.set('search', params.search);
    if (params?.source && params.source !== 'all') qs.set('source', params.source);
    const query = qs.toString() ? `?${qs.toString()}` : '';
    return request<{ tracks: TrackRecord[]; stats: LibraryStats }>(`/api/tracks${query}`);
  },

  scanLibrary() {
    return request<{
      result: {
        totalFound: number;
        addedOrUpdated: number;
        skippedUnchanged: number;
        removedMissing: number;
      };
      stats: LibraryStats;
    }>('/api/tracks/scan', { method: 'POST', body: '{}' });
  },

  scrapeTrack(
    id: string,
    payload?: {
      preferredSource?: ScraperSourceId;
      queryOverride?: { title?: string; artist?: string; album?: string };
      collectAllCandidates?: boolean;
    }
  ) {
    return request<{ track: TrackRecord; stats: LibraryStats }>(
      `/api/tracks/${id}/scrape`,
      { method: 'POST', body: JSON.stringify(payload || {}) }
    );
  },

  applyCandidate(id: string, candidateId: string) {
    return request<{ track: TrackRecord; stats: LibraryStats }>(
      `/api/tracks/${id}/apply-candidate`,
      { method: 'POST', body: JSON.stringify({ candidateId }) }
    );
  },

  updateMetadata(id: string, meta: Partial<TrackMetadata>) {
    return request<{ track: TrackRecord; stats: LibraryStats }>(
      `/api/tracks/${id}/metadata`,
      { method: 'PATCH', body: JSON.stringify(meta) }
    );
  },

  scrapeAll(trackIds?: string[]) {
    return request<{
      queued: boolean;
      stats: LibraryStats;
    }>('/api/tracks/scrape-all', {
      method: 'POST',
      body: JSON.stringify(trackIds ? { trackIds } : {}),
    });
  },

  organizeTrack(id: string) {
    return request<{ track: TrackRecord; stats: LibraryStats }>(
      `/api/tracks/${id}/organize`,
      { method: 'POST', body: '{}' }
    );
  },

  undoOrganizeTrack(id: string) {
    return request<{ track: TrackRecord; stats: LibraryStats }>(
      `/api/tracks/${id}/undo-organize`,
      { method: 'POST', body: '{}' }
    );
  },

  undoOrganizeAll(trackIds?: string[]) {
    return request<{
      queued: boolean;
      stats: LibraryStats;
    }>('/api/tracks/undo-organize-all', {
      method: 'POST',
      body: JSON.stringify(trackIds ? { trackIds } : {}),
    });
  },

  organizeAll(trackIds?: string[]) {
    return request<{
      queued: boolean;
      stats: LibraryStats;
    }>('/api/tracks/organize-all', {
      method: 'POST',
      body: JSON.stringify(trackIds ? { trackIds } : {}),
    });
  },

  getAuditTracks(search?: string) {
    const query = search?.trim() ? `?search=${encodeURIComponent(search.trim())}` : '';
    return request<{ tracks: AuditTrackItem[]; stats: LibraryStats }>(
      `/api/audit/tracks${query}`
    );
  },

  auditTrack(id: string) {
    return request<{ track: AuditTrackItem; stats: LibraryStats }>(
      `/api/tracks/${id}/audit`,
      { method: 'POST', body: '{}' }
    );
  },

  auditCheckBatch(trackIds: string[]) {
    return request<{ queued: boolean; count: number }>('/api/audit/check', {
      method: 'POST',
      body: JSON.stringify({ trackIds }),
    });
  },

  getSettings() {
    return request<{ settings: AppSettings }>('/api/settings');
  },

  saveSettings(settings: Partial<AppSettings>) {
    return request<{ settings: AppSettings; automationStatus?: AutomationRuntimeStatus }>(
      '/api/settings',
      {
        method: 'PUT',
        body: JSON.stringify(settings),
      }
    );
  },

  testAiConnection(ai: Partial<AiSettings>) {
    return request<{ ok: boolean; endpoint?: string; reply?: string; error?: string }>(
      '/api/settings/ai/test',
      {
        method: 'POST',
        body: JSON.stringify(ai),
      }
    );
  },

  getAutomationStatus() {
    return request<{ status: AutomationRuntimeStatus }>('/api/automation/status');
  },

  runAutomationNow() {
    return request<{ status: AutomationRuntimeStatus; stats: LibraryStats }>(
      '/api/automation/run-now',
      {
        method: 'POST',
      }
    );
  },

  previewTemplate(pathTemplate: string) {
    return request<{ preview: RenderedTargetPath }>('/api/settings/preview-template', {
      method: 'POST',
      body: JSON.stringify({ pathTemplate }),
    });
  },

  browseDir(dir?: string) {
    const q = dir ? `?dir=${encodeURIComponent(dir)}` : '';
    return request<{
      current: string;
      parent: string | null;
      entries: DirectoryEntry[];
    }>(`/api/fs/browse${q}`);
  },

  getTasks() {
    return request<{ tasks: TaskHistoryItem[] }>('/api/tasks');
  },

  clearTasks() {
    return request<{ cleared: number; tasks: TaskHistoryItem[] }>('/api/tasks', {
      method: 'DELETE',
    });
  },

  getActiveTasks() {
    return request<{ activeTasks: ActiveTaskState[] }>('/api/tasks/active');
  },

  getVersion() {
    return request<{ version: string }>('/api/version');
  },

  getEnvironment() {
    return request<{ environment: EnvironmentInfo }>('/api/environment');
  },

  getAuthStatus() {
    return request<AuthStatus>('/api/auth/status');
  },

  setupPassword(password: string) {
    return request<AuthStatus>('/api/auth/setup', {
      method: 'POST',
      body: JSON.stringify({ password }),
    });
  },

  login(password: string) {
    return request<AuthStatus>('/api/auth/login', {
      method: 'POST',
      body: JSON.stringify({ password }),
    });
  },

  logout() {
    return request<AuthStatus>('/api/auth/logout', {
      method: 'POST',
    });
  },

  changePassword(currentPassword: string, newPassword: string) {
    return request<AuthStatus>('/api/auth/change-password', {
      method: 'POST',
      body: JSON.stringify({ currentPassword, newPassword }),
    });
  },

  subscribeEvents(
    onProgress: (evt: TaskProgressEvent) => void,
    onActiveTasks?: (tasks: ActiveTaskState[]) => void
  ): () => void {
    const es = new EventSource('/api/events');
    es.addEventListener('progress', (ev) => {
      try {
        const parsed = JSON.parse((ev as MessageEvent).data) as TaskProgressEvent;
        onProgress(parsed);
      } catch {
        // ignore malformed event
      }
    });
    if (onActiveTasks) {
      es.addEventListener('active-tasks', (ev) => {
        try {
          const parsed = JSON.parse((ev as MessageEvent).data) as ActiveTaskState[];
          onActiveTasks(parsed);
        } catch {
          // ignore malformed event
        }
      });
    }
    return () => es.close();
  },
};
