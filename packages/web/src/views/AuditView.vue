<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import {
  ScanSearch,
  Sparkles,
  RefreshCw,
  Search,
  Loader2,
  FolderTree,
  List,
  Cpu,
  ChevronRight,
} from 'lucide-vue-next';
import type { AuditTrackItem } from '@sonictag/shared';
import { api } from '../api/client';
import { useLibraryStore } from '../stores/library';
import { useSettingsStore } from '../stores/settings';
import PopConfirm from '../components/ui/PopConfirm.vue';
import CustomCheckbox from '../components/ui/CustomCheckbox.vue';
import AuditTrackRow from '../components/AuditTrackRow.vue';
import TrackDetailPanel from '../components/TrackDetailPanel.vue';

const emit = defineEmits<{
  (e: 'open-ai-settings'): void;
}>();

const library = useLibraryStore();
const settingsStore = useSettingsStore();

type AuditFilter = 'all' | 'unaudited' | 'high' | 'warn' | 'low';

const items = ref<AuditTrackItem[]>([]);
const loading = ref(false);
const searchQuery = ref('');
const activeFilter = ref<AuditFilter>('all');
const viewMode = ref<'folder' | 'flat'>('folder');
const checkedIds = ref<Set<string>>(new Set());
const singleAuditingIds = ref<Set<string>>(new Set());
const selectedTrackId = ref<string | null>(null);
const expandedDirs = ref<Set<string>>(new Set());

const selectedTrack = computed(
  () => items.value.find((t) => t.id === selectedTrackId.value) || null
);

const aiConfigured = computed(() =>
  Boolean(
    settingsStore.settings.ai?.enabled &&
      settingsStore.settings.ai?.apiKey?.trim() &&
      settingsStore.settings.ai?.model?.trim()
  )
);

async function fetchAuditTracks(silent = false) {
  if (!silent) loading.value = true;
  try {
    const res = await api.getAuditTracks(searchQuery.value);
    items.value = res.tracks;
  } catch (err) {
    if (!silent) {
      library.pushToast('error', err instanceof Error ? err.message : '加载核对列表失败');
    }
  } finally {
    if (!silent) loading.value = false;
  }
}

onMounted(() => {
  fetchAuditTracks();
});

let searchTimer: ReturnType<typeof setTimeout> | null = null;
watch(searchQuery, () => {
  if (searchTimer) clearTimeout(searchTimer);
  searchTimer = setTimeout(() => {
    fetchAuditTracks();
  }, 260);
});

watch(
  () => library.auditRefreshTick,
  () => {
    fetchAuditTracks(true);
  }
);

// Keep AuditView synced immediately when user edits/rescrapes/organizes via TrackDetailPanel
watch(
  () => {
    const id = selectedTrackId.value;
    const sel = id ? library.tracks.find((t) => t.id === id) : null;
    return [id, sel ? `${sel.updatedAt}|${sel.status}|${sel.matchedSource}` : null] as const;
  },
  ([nextId, nextSig], [prevId, prevSig]) => {
    if (nextId && nextId === prevId && nextSig && nextSig !== prevSig) {
      fetchAuditTracks(true);
    }
  }
);

const stats = computed(() => {
  let unaudited = 0;
  let high = 0;
  let warn = 0;
  let low = 0;
  for (const t of items.value) {
    if (!t.aiAudit || t.isAuditStale) {
      unaudited++;
    } else if (t.aiAudit.accuracy >= 90) {
      high++;
    } else if (t.aiAudit.accuracy >= 70) {
      warn++;
    } else {
      low++;
    }
  }
  return {
    total: items.value.length,
    unaudited,
    high,
    warn,
    low,
  };
});

const filteredItems = computed(() => {
  return items.value.filter((t) => {
    if (activeFilter.value === 'unaudited') return !t.aiAudit || t.isAuditStale;
    if (activeFilter.value === 'high') {
      return Boolean(t.aiAudit && !t.isAuditStale && t.aiAudit.accuracy >= 90);
    }
    if (activeFilter.value === 'warn') {
      return Boolean(
        t.aiAudit && !t.isAuditStale && t.aiAudit.accuracy >= 70 && t.aiAudit.accuracy < 90
      );
    }
    if (activeFilter.value === 'low') {
      return Boolean(t.aiAudit && !t.isAuditStale && t.aiAudit.accuracy < 70);
    }
    return true;
  });
});

interface FolderGroup {
  dir: string;
  tracks: AuditTrackItem[];
  auditedCount: number;
  issueCount: number;
  avgAccuracy: number | null;
}

const folderGroups = computed<FolderGroup[]>(() => {
  const map = new Map<string, AuditTrackItem[]>();
  for (const t of filteredItems.value) {
    const normalized = t.relativePath.replace(/\\/g, '/');
    const idx = normalized.lastIndexOf('/');
    const dir = idx > 0 ? normalized.slice(0, idx) : '根目录';
    const list = map.get(dir) || [];
    list.push(t);
    map.set(dir, list);
  }
  return Array.from(map.entries()).map(([dir, tracks]) => {
    const audited = tracks.filter((t) => t.aiAudit && !t.isAuditStale);
    const issueCount = audited.filter((t) => (t.aiAudit?.accuracy || 0) < 90).length;
    const avgAccuracy =
      audited.length > 0
        ? Math.round(
            audited.reduce((sum, t) => sum + (t.aiAudit?.accuracy || 0), 0) / audited.length
          )
        : null;
    return {
      dir,
      tracks,
      auditedCount: audited.length,
      issueCount,
      avgAccuracy,
    };
  });
});

function toggleDirExpanded(dir: string) {
  const next = new Set(expandedDirs.value);
  if (next.has(dir)) next.delete(dir);
  else next.add(dir);
  expandedDirs.value = next;
}

const allDirsExpanded = computed(
  () =>
    folderGroups.value.length > 0 &&
    folderGroups.value.every((g) => expandedDirs.value.has(g.dir))
);

function toggleExpandAllDirs() {
  if (allDirsExpanded.value) {
    expandedDirs.value = new Set();
  } else {
    expandedDirs.value = new Set(folderGroups.value.map((g) => g.dir));
  }
}

function toggleChecked(id: string) {
  const next = new Set(checkedIds.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  checkedIds.value = next;
}

function isFolderAllChecked(tracks: AuditTrackItem[]): boolean {
  return tracks.length > 0 && tracks.every((t) => checkedIds.value.has(t.id));
}

function toggleFolderChecked(tracks: AuditTrackItem[]) {
  const next = new Set(checkedIds.value);
  if (isFolderAllChecked(tracks)) {
    for (const t of tracks) next.delete(t.id);
  } else {
    for (const t of tracks) next.add(t.id);
  }
  checkedIds.value = next;
}

function clearChecked() {
  checkedIds.value = new Set();
}

function isTrackChecking(id: string): boolean {
  return singleAuditingIds.value.has(id) || library.isTrackAuditing(id);
}

async function runSingleAudit(track: AuditTrackItem) {
  if (!aiConfigured.value) {
    library.pushToast('info', '请先在系统设置 → AI 配置中启用并配置模型');
    emit('open-ai-settings');
    return;
  }
  const next = new Set(singleAuditingIds.value);
  next.add(track.id);
  singleAuditingIds.value = next;
  try {
    const res = await api.auditTrack(track.id);
    const idx = items.value.findIndex((i) => i.id === track.id);
    if (idx >= 0) {
      items.value.splice(idx, 1, res.track);
    }
    const acc = res.track.aiAudit?.accuracy ?? 0;
    library.pushToast(
      acc >= 70 ? 'success' : 'info',
      `核对完成：${track.fileName}（准确率 ${acc}%）`
    );
  } catch (err) {
    library.pushToast('error', err instanceof Error ? err.message : 'AI 核对失败');
  } finally {
    const after = new Set(singleAuditingIds.value);
    after.delete(track.id);
    singleAuditingIds.value = after;
  }
}

async function runBatchAudit(trackIds: string[]) {
  if (trackIds.length === 0) return;
  if (!aiConfigured.value) {
    library.pushToast('info', '请先在系统设置 → AI 配置中启用并配置模型');
    emit('open-ai-settings');
    return;
  }
  try {
    await api.auditCheckBatch(trackIds);
    await library.fetchActiveTasks();
    library.pushToast('info', `已提交 ${trackIds.length} 首曲目的 AI 核对任务`);
    clearChecked();
  } catch (err) {
    library.pushToast('error', err instanceof Error ? err.message : '提交 AI 核对失败');
  }
}
</script>

<template>
  <div class="flex h-full min-h-0 flex-col gap-4">
    <!-- Top Header -->
    <div class="flex shrink-0 flex-wrap items-center justify-between gap-3">
      <div>
        <h2
          class="flex items-center gap-2 text-xl font-semibold tracking-tight text-slate-900 dark:text-white"
        >
          <ScanSearch class="h-5 w-5 text-[#DB2777] dark:text-[#EC4899]" />
          <span>AI 核对</span>
        </h2>
        <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
          对比整理前后的文件名、标签、封面与歌词差异，按需选择单曲或专辑调用 AI 核对准确率
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-2">
        <button
          type="button"
          :disabled="loading"
          class="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 disabled:opacity-50 dark:border-white/[0.1] dark:bg-[#192134] dark:text-slate-200 dark:hover:bg-white/[0.08]"
          @click="fetchAuditTracks()"
        >
          <RefreshCw :class="['h-3.5 w-3.5', loading ? 'animate-spin' : '']" />
          刷新
        </button>

        <PopConfirm
          title="确认对已选曲目执行 AI 核对？"
          :description="`将按曲目逐首调用 AI 核对文件名、全标签、封面与歌词（共 ${checkedIds.size} 首）。`"
          confirm-text="开始核对"
          variant="primary"
          placement="bottom-end"
          :disabled="checkedIds.size === 0 || !aiConfigured"
          @confirm="runBatchAudit(Array.from(checkedIds))"
        >
          <button
            type="button"
            :disabled="checkedIds.size === 0 || !aiConfigured"
            class="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-lg bg-[#DB2777] px-3.5 text-xs font-medium text-white shadow-xs transition-colors hover:bg-[#BE185D] disabled:cursor-not-allowed disabled:opacity-40 dark:bg-[#EC4899] dark:text-black dark:hover:bg-[#F472B6]"
          >
            <Loader2 v-if="library.isBatchAuditing" class="h-3.5 w-3.5 animate-spin" />
            <Sparkles v-else class="h-3.5 w-3.5" />
            <span>AI 核对已选 ({{ checkedIds.size }})</span>
          </button>
        </PopConfirm>
      </div>
    </div>

    <!-- AI not configured banner -->
    <div
      v-if="!aiConfigured"
      class="flex shrink-0 flex-wrap items-center justify-between gap-3 rounded-xl border border-amber-200 bg-amber-50 px-4 py-3 text-xs text-amber-800 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-200"
    >
      <div class="flex items-center gap-2">
        <Cpu class="h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
        <span>尚未启用或未配置完整的 AI 模型接口，启用后即可对任意曲目按需发起 AI 核对。</span>
      </div>
      <button
        type="button"
        class="cursor-pointer rounded-lg bg-amber-600 px-3 py-1.5 text-xs font-medium text-white transition-colors hover:bg-amber-700 dark:bg-amber-500 dark:text-black dark:hover:bg-amber-400"
        @click="emit('open-ai-settings')"
      >
        前往配置 AI
      </button>
    </div>

    <!-- Filter & Search Bar -->
    <div class="flex shrink-0 flex-wrap items-center justify-between gap-3">
      <div class="flex flex-wrap items-center gap-1.5">
        <button
          v-for="tab in [
            { id: 'all', label: `全部 (${stats.total})` },
            { id: 'unaudited', label: `未核对/待复核 (${stats.unaudited})` },
            { id: 'high', label: `≥90% 准确 (${stats.high})` },
            { id: 'warn', label: `70-89% 疑点 (${stats.warn})` },
            { id: 'low', label: `<70% 错配 (${stats.low})` },
          ]"
          :key="tab.id"
          type="button"
          :class="[
            'cursor-pointer rounded-lg border px-2.5 py-1.5 text-xs font-medium transition-colors',
            activeFilter === tab.id
              ? 'border-[#DB2777] bg-pink-50 text-[#BE185D] dark:border-[#EC4899] dark:bg-[#EC4899]/15 dark:text-pink-200'
              : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50 dark:border-white/[0.08] dark:bg-[#192134] dark:text-slate-300 dark:hover:bg-white/[0.06]',
          ]"
          @click="activeFilter = tab.id as AuditFilter"
        >
          {{ tab.label }}
        </button>
      </div>

      <div class="flex items-center gap-2">
        <button
          v-if="viewMode === 'folder' && folderGroups.length > 0"
          type="button"
          class="inline-flex h-8 cursor-pointer items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 text-xs font-medium text-slate-600 transition-colors hover:bg-slate-50 dark:border-white/[0.1] dark:bg-[#192134] dark:text-slate-300 dark:hover:bg-white/[0.06]"
          @click="toggleExpandAllDirs"
        >
          {{ allDirsExpanded ? '全部收起' : '全部展开' }}
        </button>

        <div class="relative">
          <Search
            class="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-400"
          />
          <input
            v-model="searchQuery"
            type="text"
            placeholder="搜索文件名、歌名、歌手或专辑..."
            class="h-8 w-56 rounded-lg border border-slate-200 bg-white pr-3 pl-8 text-xs text-slate-900 placeholder:text-slate-400 focus:border-[#DB2777] focus:outline-none dark:border-white/[0.1] dark:bg-[#192134] dark:text-white dark:focus:border-[#EC4899]"
          />
        </div>

        <div
          class="inline-flex rounded-lg border border-slate-200 bg-white p-0.5 dark:border-white/[0.1] dark:bg-[#192134]"
        >
          <button
            type="button"
            title="按文件夹分组"
            :class="[
              'flex h-7 cursor-pointer items-center gap-1 rounded-md px-2 text-xs font-medium transition-colors',
              viewMode === 'folder'
                ? 'bg-[#DB2777] text-white dark:bg-[#EC4899] dark:text-black'
                : 'text-slate-600 hover:text-slate-900 dark:text-slate-300 dark:hover:text-white',
            ]"
            @click="viewMode = 'folder'"
          >
            <FolderTree class="h-3.5 w-3.5" />
            <span>文件夹</span>
          </button>
          <button
            type="button"
            title="平铺列表"
            :class="[
              'flex h-7 cursor-pointer items-center gap-1 rounded-md px-2 text-xs font-medium transition-colors',
              viewMode === 'flat'
                ? 'bg-[#DB2777] text-white dark:bg-[#EC4899] dark:text-black'
                : 'text-slate-600 hover:text-slate-900 dark:text-slate-300 dark:hover:text-white',
            ]"
            @click="viewMode = 'flat'"
          >
            <List class="h-3.5 w-3.5" />
            <span>平铺</span>
          </button>
        </div>
      </div>
    </div>

    <!-- Main Split Layout: Scrollable List + Inline Right Detail Panel -->
    <div
      :class="[
        'relative grid min-h-0 flex-1 gap-5',
        selectedTrack ? 'xl:grid-cols-[minmax(0,1fr)_400px]' : 'grid-cols-1',
      ]"
    >
      <div class="min-h-0 min-w-0 flex-1 overflow-y-auto pr-1">
      <div
        v-if="loading && items.length === 0"
        class="flex h-48 items-center justify-center text-xs text-slate-500 dark:text-slate-400"
      >
        <Loader2 class="mr-2 h-4 w-4 animate-spin" />
        正在加载曲库信息...
      </div>

      <div
        v-else-if="filteredItems.length === 0"
        class="flex h-52 flex-col items-center justify-center rounded-xl border border-dashed border-slate-200 bg-white/70 text-center dark:border-white/[0.08] dark:bg-[#192134]/60"
      >
        <ScanSearch class="mb-2 h-8 w-8 text-slate-400 dark:text-slate-500" />
        <p class="text-sm font-medium text-slate-700 dark:text-slate-300">
          当前筛选下暂无曲目
        </p>
        <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">
          请先在「音乐曲库」扫描并刮削音乐，再回到此处按需核对
        </p>
      </div>

      <!-- Folder Grouped View (collapsed by default) -->
      <div v-else-if="viewMode === 'folder'" class="space-y-3 pb-4">
        <div
          v-for="group in folderGroups"
          :key="group.dir"
          class="overflow-hidden rounded-xl border border-slate-200 bg-white shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
        >
          <!-- Folder Header (click to expand/collapse) -->
          <div
            class="relative z-10 flex cursor-pointer flex-wrap items-center justify-between gap-2 bg-slate-50 px-4 py-2.5 transition-colors hover:bg-slate-100 dark:bg-[#131B2E] dark:hover:bg-[#1E2940]"
            @click="toggleDirExpanded(group.dir)"
          >
            <div class="flex min-w-0 items-center gap-2.5">
              <div @click.stop>
                <CustomCheckbox
                  :model-value="isFolderAllChecked(group.tracks)"
                  :aria-label="`勾选目录 ${group.dir}`"
                  @update:model-value="toggleFolderChecked(group.tracks)"
                />
              </div>
              <ChevronRight
                :class="[
                  'h-4 w-4 shrink-0 text-slate-400 transition-transform duration-300 ease-[cubic-bezier(0.34,1.56,0.64,1)]',
                  expandedDirs.has(group.dir) ? 'rotate-90 text-[#DB2777] dark:text-[#EC4899]' : '',
                ]"
              />
              <span class="truncate text-xs font-semibold text-slate-800 dark:text-slate-100">
                {{ group.dir }}
              </span>
              <span class="shrink-0 text-[11px] text-slate-500 dark:text-slate-400">
                {{ group.tracks.length }} 首
              </span>
              <span
                v-if="group.auditedCount > 0 && group.auditedCount < group.tracks.length"
                class="shrink-0 rounded-full bg-slate-200/80 px-2 py-0.5 text-[11px] text-slate-600 dark:bg-white/[0.08] dark:text-slate-300"
              >
                已核对 {{ group.auditedCount }}/{{ group.tracks.length }}
              </span>
              <span
                v-if="group.avgAccuracy !== null"
                :class="[
                  'shrink-0 rounded-full px-2 py-0.5 text-[11px] font-semibold tabular-nums',
                  group.avgAccuracy >= 90
                    ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-500/20 dark:text-emerald-300'
                    : group.avgAccuracy >= 70
                      ? 'bg-amber-100 text-amber-800 dark:bg-amber-500/20 dark:text-amber-300'
                      : 'bg-red-100 text-red-700 dark:bg-red-500/20 dark:text-red-300',
                ]"
              >
                均分 {{ group.avgAccuracy }}%
              </span>
              <span
                v-if="group.issueCount > 0"
                class="shrink-0 rounded-full bg-amber-100 px-2 py-0.5 text-[11px] font-medium text-amber-800 dark:bg-amber-500/20 dark:text-amber-300"
              >
                {{ group.issueCount }} 首存疑
              </span>
            </div>

            <div @click.stop>
              <PopConfirm
                title="确认对当前文件夹执行 AI 核对？"
                :description="`将对该目录下的 ${group.tracks.length} 首曲目逐首调用 AI 核对文件名、全标签、封面与歌词。`"
                confirm-text="核对此目录"
                variant="primary"
                placement="bottom-end"
                :disabled="!aiConfigured"
                @confirm="runBatchAudit(group.tracks.map((t) => t.id))"
              >
                <button
                  type="button"
                  :disabled="!aiConfigured"
                  class="inline-flex cursor-pointer items-center gap-1 rounded-lg border border-pink-200 bg-pink-50 px-2.5 py-1 text-[11px] font-medium text-[#BE185D] transition-colors hover:bg-pink-100 disabled:cursor-not-allowed disabled:opacity-40 dark:border-[#EC4899]/30 dark:bg-[#EC4899]/15 dark:text-pink-200 dark:hover:bg-[#EC4899]/25"
                >
                  <Sparkles class="h-3 w-3" />
                  核对此文件夹 ({{ group.tracks.length }})
                </button>
              </PopConfirm>
            </div>
          </div>

          <Transition name="folder-reveal">
            <div
              v-if="expandedDirs.has(group.dir)"
              class="divide-y divide-slate-100 border-t border-slate-200 dark:divide-white/[0.06] dark:border-white/[0.08]"
            >
              <AuditTrackRow
                v-for="track in group.tracks"
                :key="track.id"
                :track="track"
                :checked="checkedIds.has(track.id)"
                :checking="isTrackChecking(track.id)"
                :ai-configured="aiConfigured"
                @toggle-check="toggleChecked(track.id)"
                @run-audit="runSingleAudit(track)"
                @open-in-library="selectedTrackId = track.id"
              />
            </div>
          </Transition>
        </div>
      </div>

      <!-- Flat List View -->
      <div
        v-else
        class="divide-y divide-slate-100 overflow-hidden rounded-xl border border-slate-200 bg-white shadow-xs dark:divide-white/[0.06] dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
      >
        <AuditTrackRow
          v-for="track in filteredItems"
          :key="track.id"
          :track="track"
          :checked="checkedIds.has(track.id)"
          :checking="isTrackChecking(track.id)"
          :ai-configured="aiConfigured"
          @toggle-check="toggleChecked(track.id)"
          @run-audit="runSingleAudit(track)"
          @open-in-library="selectedTrackId = track.id"
        />
      </div>
      </div>

      <Transition name="drawer-right">
        <TrackDetailPanel
          v-if="selectedTrack"
          :track="selectedTrack"
          @close="selectedTrackId = null"
        />
      </Transition>
    </div>
  </div>
</template>
