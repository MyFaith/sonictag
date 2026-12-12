import { defineStore } from 'pinia';
import { ref, computed } from 'vue';
import type {
  ActiveTaskState,
  LibraryStats,
  ScraperSourceId,
  TaskHistoryItem,
  TaskProgressEvent,
  TrackMetadata,
  TrackRecord,
  TrackStatus,
} from '@sonictag/shared';
import { api } from '../api/client';

export interface ToastItem {
  id: number;
  type: 'success' | 'error' | 'info';
  message: string;
}

export const useLibraryStore = defineStore('library', () => {
  const tracks = ref<TrackRecord[]>([]);
  const stats = ref<LibraryStats>({
    total: 0,
    pendingScrape: 0,
    pendingOrganize: 0,
    organized: 0,
    error: 0,
  });
  const tasks = ref<TaskHistoryItem[]>([]);

  const statusFilter = ref<TrackStatus | 'all'>('all');
  const sourceFilter = ref<ScraperSourceId | 'all'>('all');
  const searchQuery = ref('');

  const selectedTrackId = ref<string | null>(null);
  const checkedIds = ref<Set<string>>(new Set());

  const loading = ref(false);
  const busyAction = ref<string | null>(null);
  const activeTasks = ref<ActiveTaskState[]>([]);
  const activeProgress = ref<TaskProgressEvent | null>(null);
  const toasts = ref<ToastItem[]>([]);
  let toastSeq = 0;

  const selectedTrack = computed(
    () => tracks.value.find((t) => t.id === selectedTrackId.value) || null
  );

  const isBatchScanning = computed(
    () =>
      busyAction.value === 'scan' ||
      activeTasks.value.some((t) => t.type === 'scan' && t.scope === 'batch')
  );
  const isBatchScraping = computed(
    () =>
      busyAction.value === 'scrape-all' ||
      activeTasks.value.some((t) => t.type === 'scrape' && t.scope === 'batch')
  );
  const isBatchOrganizing = computed(
    () =>
      busyAction.value === 'organize-all' ||
      activeTasks.value.some((t) => t.type === 'organize' && t.scope === 'batch')
  );
  const isBatchAuditing = computed(() =>
    activeTasks.value.some((t) => t.type === 'audit')
  );
  const hasAnyBatchTask = computed(
    () => isBatchScanning.value || isBatchScraping.value || isBatchOrganizing.value
  );
  const auditRefreshTick = ref(0);

  const settlingTrackActions = ref<Map<string, 'scrape' | 'organize'>>(new Map());

  function isTrackScraping(trackId: string): boolean {
    if (busyAction.value === `scrape:${trackId}`) return true;
    if (settlingTrackActions.value.get(trackId) === 'scrape') return true;
    return activeTasks.value.some(
      (t) => t.type === 'scrape' && t.trackIds.includes(trackId)
    );
  }

  function isTrackOrganizing(trackId: string): boolean {
    if (busyAction.value === `organize:${trackId}`) return true;
    if (settlingTrackActions.value.get(trackId) === 'organize') return true;
    return activeTasks.value.some(
      (t) => t.type === 'organize' && t.trackIds.includes(trackId)
    );
  }

  function isTrackAuditing(trackId: string): boolean {
    if (busyAction.value === `audit:${trackId}`) return true;
    return activeTasks.value.some(
      (t) => t.type === 'audit' && t.trackIds.includes(trackId)
    );
  }

  function isTrackBusy(trackId: string): boolean {
    return isTrackScraping(trackId) || isTrackOrganizing(trackId);
  }

  async function fetchActiveTasks() {
    try {
      const res = await api.getActiveTasks();
      activeTasks.value = res.activeTasks;
    } catch {
      // ignore
    }
  }

  function pushToast(type: ToastItem['type'], message: string) {
    const id = ++toastSeq;
    toasts.value.push({ id, type, message });
    setTimeout(() => {
      toasts.value = toasts.value.filter((t) => t.id !== id);
    }, 4200);
  }

  function dismissToast(id: number) {
    toasts.value = toasts.value.filter((t) => t.id !== id);
  }

  async function fetchTracks() {
    loading.value = true;
    const settlingSnapshot = Array.from(settlingTrackActions.value.keys());
    try {
      const res = await api.getTracks({
        status: statusFilter.value,
        source: sourceFilter.value,
        search: searchQuery.value,
      });
      tracks.value = res.tracks;
      stats.value = res.stats;
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '加载曲库失败');
    } finally {
      if (settlingSnapshot.length > 0) {
        const next = new Map(settlingTrackActions.value);
        for (const id of settlingSnapshot) {
          next.delete(id);
        }
        settlingTrackActions.value = next;
      }
      loading.value = false;
    }
  }

  async function fetchTasks() {
    try {
      const res = await api.getTasks();
      tasks.value = res.tasks;
    } catch {
      // ignore
    }
  }

  async function clearTasks() {
    try {
      const res = await api.clearTasks();
      tasks.value = res.tasks;
      pushToast(
        'success',
        res.cleared > 0 ? `已清理 ${res.cleared} 条任务日志` : '暂无可清理的历史日志'
      );
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '清理日志失败');
    }
  }

  const STATUS_SORT_ORDER: Record<TrackStatus, number> = {
    pending_scrape: 1,
    pending_organize: 2,
    error: 3,
    organized: 4,
  };

  function sortTracksList(list: TrackRecord[]) {
    list.sort((a, b) => {
      const sa = STATUS_SORT_ORDER[a.status] ?? 5;
      const sb = STATUS_SORT_ORDER[b.status] ?? 5;
      if (sa !== sb) return sa - sb;
      const ta = new Date(a.createdAt).getTime();
      const tb = new Date(b.createdAt).getTime();
      if (ta !== tb) return tb - ta;
      const ga = a.albumGroupKey.localeCompare(b.albumGroupKey);
      if (ga !== 0) return ga;
      return a.fileName.localeCompare(b.fileName);
    });
  }

  function replaceTrack(updated: TrackRecord) {
    const idx = tracks.value.findIndex((t) => t.id === updated.id);
    if (idx < 0) return;

    const mismatchStatus =
      statusFilter.value !== 'all' && updated.status !== statusFilter.value;
    const mismatchSource =
      sourceFilter.value !== 'all' && updated.matchedSource !== sourceFilter.value;

    if (mismatchStatus || mismatchSource) {
      tracks.value.splice(idx, 1);
      if (checkedIds.value.has(updated.id)) {
        const next = new Set(checkedIds.value);
        next.delete(updated.id);
        checkedIds.value = next;
      }
      if (selectedTrackId.value === updated.id) {
        selectedTrackId.value = null;
      }
    } else {
      tracks.value[idx] = updated;
      sortTracksList(tracks.value);
    }
  }

  async function scan() {
    busyAction.value = 'scan';
    try {
      const res = await api.scanLibrary();
      stats.value = res.stats;
      await fetchTracks();
      await fetchTasks();
      pushToast(
        'success',
        `增量扫描完成：发现 ${res.result.totalFound} 首，新增/更新 ${res.result.addedOrUpdated} 首`
      );
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '扫描失败');
    } finally {
      busyAction.value = null;
    }
  }

  async function scrapeOne(
    trackId: string,
    options?: {
      preferredSource?: ScraperSourceId;
      queryOverride?: { title?: string; artist?: string; album?: string };
    }
  ) {
    busyAction.value = `scrape:${trackId}`;
    try {
      const res = await api.scrapeTrack(trackId, {
        ...options,
        collectAllCandidates: true,
      });
      replaceTrack(res.track);
      stats.value = res.stats;
      if (res.track.matchedSource) {
        pushToast('success', `刮削成功：${res.track.scrapedMeta?.title || res.track.fileName}`);
      } else {
        pushToast('info', res.track.lastError || '未找到匹配元数据');
      }
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '刮削失败');
    } finally {
      busyAction.value = null;
    }
  }

  async function applyCandidate(trackId: string, candidateId: string) {
    busyAction.value = `apply:${trackId}`;
    try {
      const res = await api.applyCandidate(trackId, candidateId);
      replaceTrack(res.track);
      stats.value = res.stats;
      pushToast('success', '已应用选中的元数据候选');
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '应用候选失败');
    } finally {
      busyAction.value = null;
    }
  }

  async function saveManualMetadata(trackId: string, meta: Partial<TrackMetadata>) {
    busyAction.value = `meta:${trackId}`;
    try {
      const res = await api.updateMetadata(trackId, meta);
      replaceTrack(res.track);
      stats.value = res.stats;
      pushToast('success', '元数据已保存');
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '保存元数据失败');
    } finally {
      busyAction.value = null;
    }
  }

  async function scrapeAll(trackIds?: string[]) {
    try {
      const res = await api.scrapeAll(trackIds);
      stats.value = res.stats;
      await fetchActiveTasks();
      pushToast('info', '已提交后台刮削任务，可继续操作其他目录');
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '提交刮削任务失败');
    }
  }

  async function organizeOne(trackId: string) {
    busyAction.value = `organize:${trackId}`;
    try {
      const res = await api.organizeTrack(trackId);
      replaceTrack(res.track);
      stats.value = res.stats;
      pushToast('success', `整理完成：${res.track.fileName}`);
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '整理失败');
    } finally {
      busyAction.value = null;
    }
  }

  async function undoOrganizeOne(trackId: string) {
    busyAction.value = `undo:${trackId}`;
    try {
      const res = await api.undoOrganizeTrack(trackId);
      replaceTrack(res.track);
      stats.value = res.stats;
      await fetchTasks();
      pushToast('success', `已撤销整理：${res.track.fileName}`);
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '撤销整理失败');
    } finally {
      busyAction.value = null;
    }
  }

  async function undoOrganizeAll(trackIds?: string[]) {
    try {
      const res = await api.undoOrganizeAll(trackIds);
      stats.value = res.stats;
      await fetchActiveTasks();
      pushToast('info', '已提交后台撤销任务，可继续操作其他目录');
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '提交撤销任务失败');
    }
  }

  async function organizeAll(trackIds?: string[]) {
    try {
      const res = await api.organizeAll(trackIds);
      stats.value = res.stats;
      await fetchActiveTasks();
      pushToast('info', '已提交后台整理任务，可继续操作其他目录');
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '提交整理任务失败');
    }
  }

  function toggleChecked(id: string) {
    const next = new Set(checkedIds.value);
    if (next.has(id)) next.delete(id);
    else next.add(id);
    checkedIds.value = next;
  }

  function toggleAllChecked() {
    if (checkedIds.value.size === tracks.value.length && tracks.value.length > 0) {
      checkedIds.value = new Set();
    } else {
      checkedIds.value = new Set(tracks.value.map((t) => t.id));
    }
  }

  function clearChecked() {
    checkedIds.value = new Set();
  }

  let unsubscribe: (() => void) | null = null;
  function connectEvents() {
    if (unsubscribe) return;
    fetchActiveTasks();
    unsubscribe = api.subscribeEvents(
      (evt) => {
        activeProgress.value = evt;
        if (evt.phase === 'completed' || evt.phase === 'failed') {
          fetchTracks();
          fetchTasks();
          if (evt.type === 'audit') {
            auditRefreshTick.value++;
          }
          setTimeout(() => {
            if (activeProgress.value?.taskId === evt.taskId) {
              activeProgress.value = null;
            }
          }, 3500);
        } else if (evt.type === 'audit' && evt.phase === 'progress') {
          auditRefreshTick.value++;
        }
      },
      (list) => {
        const nextIds = new Set(list.map((t) => t.taskId));
        const finishedTasks = activeTasks.value.filter(
          (t) =>
            (t.type === 'scrape' || t.type === 'organize') &&
            !nextIds.has(t.taskId)
        );
        if (finishedTasks.length > 0) {
          const nextSettling = new Map(settlingTrackActions.value);
          for (const t of finishedTasks) {
            for (const trackId of t.trackIds) {
              nextSettling.set(trackId, t.type as 'scrape' | 'organize');
            }
          }
          settlingTrackActions.value = nextSettling;
          fetchTracks();
        }
        activeTasks.value = list;
      }
    );
  }

  return {
    tracks,
    stats,
    tasks,
    activeTasks,
    statusFilter,
    sourceFilter,
    searchQuery,
    selectedTrackId,
    selectedTrack,
    checkedIds,
    loading,
    busyAction,
    activeProgress,
    toasts,
    isBatchScanning,
    isBatchScraping,
    isBatchOrganizing,
    isBatchAuditing,
    auditRefreshTick,
    hasAnyBatchTask,
    isTrackScraping,
    isTrackOrganizing,
    isTrackAuditing,
    isTrackBusy,
    pushToast,
    dismissToast,
    fetchTracks,
    fetchTasks,
    clearTasks,
    fetchActiveTasks,
    scan,
    scrapeOne,
    applyCandidate,
    saveManualMetadata,
    scrapeAll,
    organizeOne,
    undoOrganizeOne,
    undoOrganizeAll,
    organizeAll,
    toggleChecked,
    toggleAllChecked,
    clearChecked,
    connectEvents,
  };
});
