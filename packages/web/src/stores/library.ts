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
  const hasAnyBatchTask = computed(
    () => isBatchScanning.value || isBatchScraping.value || isBatchOrganizing.value
  );

  function isTrackScraping(trackId: string): boolean {
    if (busyAction.value === `scrape:${trackId}`) return true;
    return activeTasks.value.some(
      (t) => t.type === 'scrape' && t.trackIds.includes(trackId)
    );
  }

  function isTrackOrganizing(trackId: string): boolean {
    if (busyAction.value === `organize:${trackId}`) return true;
    return activeTasks.value.some(
      (t) => t.type === 'organize' && t.trackIds.includes(trackId)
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
    busyAction.value = 'scrape-all';
    try {
      const res = await api.scrapeAll(trackIds);
      stats.value = res.stats;
      await fetchTracks();
      await fetchTasks();
      pushToast(
        'success',
        `批量刮削完成：成功 ${res.result.succeeded} / ${res.result.total}`
      );
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '批量刮削失败');
    } finally {
      busyAction.value = null;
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

  async function organizeAll(trackIds?: string[]) {
    busyAction.value = 'organize-all';
    try {
      const res = await api.organizeAll(trackIds);
      stats.value = res.stats;
      await fetchTracks();
      await fetchTasks();
      pushToast(
        'success',
        `批量整理完成：成功 ${res.result.succeeded} / ${res.result.total}`
      );
    } catch (err) {
      pushToast('error', err instanceof Error ? err.message : '批量整理失败');
    } finally {
      busyAction.value = null;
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
          setTimeout(() => {
            if (activeProgress.value?.taskId === evt.taskId) {
              activeProgress.value = null;
            }
          }, 3500);
        }
      },
      (list) => {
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
    hasAnyBatchTask,
    isTrackScraping,
    isTrackOrganizing,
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
    organizeAll,
    toggleChecked,
    toggleAllChecked,
    clearChecked,
    connectEvents,
  };
});
