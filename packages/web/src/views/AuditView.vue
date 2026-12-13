<script setup lang="ts">
import { computed, onMounted, ref, watch } from 'vue';
import {
  ScanSearch,
  Sparkles,
  RefreshCw,
  Search,
  Loader2,
  FolderTree,
  Folder,
  FolderOpen,
  ChevronsUpDown,
  CheckSquare,
  Square,
  Cpu,
  ChevronRight,
} from 'lucide-vue-next';
import type { AuditTrackItem } from '@sonictag/shared';
import { api } from '../api/client';
import { useLibraryStore } from '../stores/library';
import { useSettingsStore } from '../stores/settings';
import PopConfirm from '../components/ui/PopConfirm.vue';
import AuditTrackRow from '../components/AuditTrackRow.vue';
import TrackDetailPanel from '../components/TrackDetailPanel.vue';

const emit = defineEmits<{
  (e: 'open-ai-settings'): void;
}>();

const library = useLibraryStore();
const settingsStore = useSettingsStore();

type AuditFilter = 'all' | 'unaudited' | 'high' | 'warn' | 'low';

const ROOT_FOLDER_KEY = '__root__';
const ALL_FOLDERS_KEY = '__all__';

interface AuditFolderNode {
  key: string;
  name: string;
  children: AuditFolderNode[];
  totalCount: number;
  auditedCount: number;
  accuracySum: number;
  warnCount: number;
  lowCount: number;
  staleCount: number;
}

interface FlatAuditFolderRow {
  node: AuditFolderNode;
  depth: number;
  hasChildren: boolean;
  expanded: boolean;
}

const items = ref<AuditTrackItem[]>([]);
const loading = ref(false);
const searchQuery = ref('');
const activeFilter = ref<AuditFilter>('all');
const checkedIds = ref<Set<string>>(new Set());
const singleAuditingIds = ref<Set<string>>(new Set());
const selectedTrackId = ref<string | null>(null);

const selectedFolderKey = ref<string>(ALL_FOLDERS_KEY);
const folderSearch = ref('');
const expandedFolderKeys = ref<Set<string>>(new Set());
const hasInitializedExpand = ref(false);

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

function extractFolderPath(relativePath: string): string {
  const normalized = (relativePath || '').replace(/\\/g, '/').replace(/^\/+/, '');
  const lastSlash = normalized.lastIndexOf('/');
  if (lastSlash <= 0) return ROOT_FOLDER_KEY;
  return normalized.slice(0, lastSlash);
}

const folderTree = computed<{ roots: AuditFolderNode[]; totalFolders: number }>(() => {
  const nodeMap = new Map<string, AuditFolderNode>();

  function ensureNode(key: string, name: string): AuditFolderNode {
    let node = nodeMap.get(key);
    if (!node) {
      node = {
        key,
        name,
        children: [],
        totalCount: 0,
        auditedCount: 0,
        accuracySum: 0,
        warnCount: 0,
        lowCount: 0,
        staleCount: 0,
      };
      nodeMap.set(key, node);
    }
    return node;
  }

  function addTrackStats(node: AuditFolderNode, track: AuditTrackItem) {
    node.totalCount += 1;
    if (track.aiAudit && !track.isAuditStale) {
      node.auditedCount += 1;
      node.accuracySum += track.aiAudit.accuracy;
      if (track.aiAudit.accuracy < 70) node.lowCount += 1;
      else if (track.aiAudit.accuracy < 90) node.warnCount += 1;
    } else if (track.isAuditStale) {
      node.staleCount += 1;
    }
  }

  const topLevelKeys = new Set<string>();

  for (const track of filteredItems.value) {
    const folderPath = extractFolderPath(track.relativePath);
    if (folderPath === ROOT_FOLDER_KEY) {
      const rootNode = ensureNode(ROOT_FOLDER_KEY, '根目录');
      addTrackStats(rootNode, track);
      topLevelKeys.add(ROOT_FOLDER_KEY);
      continue;
    }

    const segments = folderPath.split('/').filter(Boolean);
    let currentKey = '';
    let parentNode: AuditFolderNode | null = null;

    for (let i = 0; i < segments.length; i++) {
      const seg = segments[i];
      currentKey = currentKey ? `${currentKey}/${seg}` : seg;
      const node = ensureNode(currentKey, seg);
      addTrackStats(node, track);

      if (parentNode) {
        if (!parentNode.children.some((c) => c.key === node.key)) {
          parentNode.children.push(node);
        }
      } else {
        topLevelKeys.add(node.key);
      }
      parentNode = node;
    }
  }

  function sortNodes(nodes: AuditFolderNode[]) {
    nodes.sort((a, b) => {
      if (a.key === ROOT_FOLDER_KEY) return -1;
      if (b.key === ROOT_FOLDER_KEY) return 1;
      return a.name.localeCompare(b.name, 'zh-CN', { numeric: true });
    });
    for (const n of nodes) {
      if (n.children.length > 0) sortNodes(n.children);
    }
  }

  const roots = [...topLevelKeys].map((k) => nodeMap.get(k)!).filter(Boolean);
  sortNodes(roots);

  return {
    roots,
    totalFolders: nodeMap.size,
  };
});

function findNodeByKey(nodes: AuditFolderNode[], key: string): AuditFolderNode | null {
  for (const n of nodes) {
    if (n.key === key) return n;
    const found = findNodeByKey(n.children, key);
    if (found) return found;
  }
  return null;
}

watch(
  () => folderTree.value.roots,
  (roots) => {
    if (!hasInitializedExpand.value && roots.length > 0) {
      const next = new Set<string>();
      for (const r of roots) {
        if (r.children.length > 0) next.add(r.key);
      }
      expandedFolderKeys.value = next;
      hasInitializedExpand.value = true;
    }

    if (selectedFolderKey.value !== ALL_FOLDERS_KEY) {
      const exists = findNodeByKey(roots, selectedFolderKey.value);
      if (!exists) {
        selectedFolderKey.value = ALL_FOLDERS_KEY;
      }
    }
  },
  { immediate: true }
);

const hasAnyParentFolder = computed(() =>
  folderTree.value.roots.some((r) => r.children.length > 0)
);

const allFoldersExpanded = computed(() => {
  const parentKeys: string[] = [];
  function collect(nodes: AuditFolderNode[]) {
    for (const n of nodes) {
      if (n.children.length > 0) {
        parentKeys.push(n.key);
        collect(n.children);
      }
    }
  }
  collect(folderTree.value.roots);
  return parentKeys.length > 0 && parentKeys.every((k) => expandedFolderKeys.value.has(k));
});

function toggleExpandAllFolders() {
  if (allFoldersExpanded.value) {
    expandedFolderKeys.value = new Set();
    return;
  }
  const next = new Set<string>();
  function collect(nodes: AuditFolderNode[]) {
    for (const n of nodes) {
      if (n.children.length > 0) {
        next.add(n.key);
        collect(n.children);
      }
    }
  }
  collect(folderTree.value.roots);
  expandedFolderKeys.value = next;
}

function toggleFolderExpand(key: string) {
  const next = new Set(expandedFolderKeys.value);
  if (next.has(key)) next.delete(key);
  else next.add(key);
  expandedFolderKeys.value = next;
}

const visibleFolderRows = computed<FlatAuditFolderRow[]>(() => {
  const q = folderSearch.value.trim().toLowerCase();
  const rows: FlatAuditFolderRow[] = [];

  if (q) {
    function searchWalk(nodes: AuditFolderNode[]) {
      for (const n of nodes) {
        const hay = `${n.name} ${n.key === ROOT_FOLDER_KEY ? '' : n.key}`.toLowerCase();
        if (hay.includes(q)) {
          rows.push({
            node: n,
            depth: 0,
            hasChildren: false,
            expanded: false,
          });
        }
        if (n.children.length > 0) searchWalk(n.children);
      }
    }
    searchWalk(folderTree.value.roots);
    return rows;
  }

  function walk(nodes: AuditFolderNode[], depth: number) {
    for (const n of nodes) {
      const hasChildren = n.children.length > 0;
      const expanded = hasChildren && expandedFolderKeys.value.has(n.key);
      rows.push({ node: n, depth, hasChildren, expanded });
      if (expanded) walk(n.children, depth + 1);
    }
  }

  walk(folderTree.value.roots, 0);
  return rows;
});

const visibleFolderTracks = computed<AuditTrackItem[]>(() => {
  const key = selectedFolderKey.value;
  if (key === ALL_FOLDERS_KEY) return filteredItems.value;
  return filteredItems.value.filter((track) => {
    const folderPath = extractFolderPath(track.relativePath);
    if (key === ROOT_FOLDER_KEY) return folderPath === ROOT_FOLDER_KEY;
    return folderPath === key || folderPath.startsWith(`${key}/`);
  });
});

const selectedFolderBreadcrumbs = computed<string[]>(() => {
  if (selectedFolderKey.value === ALL_FOLDERS_KEY) return ['全部文件夹'];
  if (selectedFolderKey.value === ROOT_FOLDER_KEY) return ['根目录'];
  return selectedFolderKey.value.split('/');
});

const activeFolderSummary = computed(() => {
  const tracks = visibleFolderTracks.value;
  const audited = tracks.filter((t) => t.aiAudit && !t.isAuditStale);
  const issueCount = audited.filter((t) => (t.aiAudit?.accuracy || 0) < 90).length;
  const avgAccuracy =
    audited.length > 0
      ? Math.round(
          audited.reduce((sum, t) => sum + (t.aiAudit?.accuracy || 0), 0) / audited.length
        )
      : null;
  return {
    total: tracks.length,
    auditedCount: audited.length,
    issueCount,
    avgAccuracy,
  };
});

function toggleChecked(id: string) {
  const next = new Set(checkedIds.value);
  if (next.has(id)) next.delete(id);
  else next.add(id);
  checkedIds.value = next;
}

const allInFolderChecked = computed(
  () =>
    visibleFolderTracks.value.length > 0 &&
    visibleFolderTracks.value.every((t) => checkedIds.value.has(t.id))
);

function toggleCheckFolderTracks() {
  const next = new Set(checkedIds.value);
  if (allInFolderChecked.value) {
    for (const t of visibleFolderTracks.value) next.delete(t.id);
  } else {
    for (const t of visibleFolderTracks.value) next.add(t.id);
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

    <!-- Compact Filter & Search Bar -->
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
            'interactive-press cursor-pointer rounded-lg border px-2.5 py-1.5 text-xs font-medium transition-colors',
            activeFilter === tab.id
              ? 'border-[#DB2777] bg-pink-50 text-[#BE185D] dark:border-[#EC4899] dark:bg-[#EC4899]/15 dark:text-pink-200'
              : 'border-slate-200 bg-white text-slate-600 hover:bg-slate-50 dark:border-white/[0.08] dark:bg-[#192134] dark:text-slate-300 dark:hover:bg-white/[0.06]',
          ]"
          @click="activeFilter = tab.id as AuditFilter"
        >
          {{ tab.label }}
        </button>
      </div>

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
    </div>

    <!-- Main Split Layout: Folder Tree + Track List + Inline Right Detail Panel -->
    <div
      :class="[
        'relative grid min-h-0 flex-1 gap-4',
        selectedTrack ? 'xl:grid-cols-[minmax(0,1fr)_400px]' : 'grid-cols-1',
      ]"
    >
      <div class="flex min-h-0 min-w-0 flex-col">
        <div
          v-if="loading && items.length === 0"
          class="flex flex-1 items-center justify-center rounded-xl border border-slate-200 bg-white py-16 text-xs text-slate-500 dark:border-white/[0.08] dark:bg-[#192134] dark:text-slate-400"
        >
          <Loader2 class="mr-2 h-4 w-4 animate-spin text-[#DB2777] dark:text-[#EC4899]" />
          正在加载曲库信息...
        </div>

        <div
          v-else-if="filteredItems.length === 0"
          class="flex flex-1 flex-col items-center justify-center rounded-xl border border-dashed border-slate-200 bg-white/70 px-6 py-16 text-center dark:border-white/[0.08] dark:bg-[#192134]/60"
        >
          <ScanSearch class="mb-2 h-8 w-8 text-slate-400 dark:text-slate-500" />
          <p class="text-sm font-medium text-slate-700 dark:text-slate-300">
            当前筛选下暂无曲目
          </p>
          <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">
            请先在「音乐曲库」扫描并刮削音乐，再回到此处按需核对
          </p>
        </div>

        <!-- Left Folder Tree + Right Folder Tracks -->
        <div
          v-else
          :class="[
            'grid min-h-0 flex-1 grid-cols-1 gap-4',
            selectedTrack
              ? 'lg:grid-cols-[220px_minmax(0,1fr)]'
              : 'lg:grid-cols-[250px_minmax(0,1fr)]',
          ]"
        >
          <!-- Left Folder Tree Sidebar -->
          <aside
            class="flex max-h-64 min-h-0 flex-col overflow-hidden rounded-xl border border-slate-200 bg-white shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none lg:max-h-none"
          >
            <!-- Tree Header -->
            <div
              class="flex shrink-0 items-center justify-between border-b border-slate-200 px-3.5 py-2.5 dark:border-white/[0.08]"
            >
              <div class="flex items-center gap-2">
                <FolderTree class="h-4 w-4 text-[#DB2777] dark:text-[#EC4899]" />
                <span class="text-xs font-semibold text-slate-800 dark:text-slate-100">
                  文件夹目录
                </span>
                <span
                  class="rounded-full bg-slate-100 px-1.5 py-0.5 text-[10px] font-medium tabular-nums text-slate-500 dark:bg-white/[0.08] dark:text-slate-400"
                >
                  {{ folderTree.totalFolders }}
                </span>
              </div>

              <button
                v-if="hasAnyParentFolder"
                type="button"
                :title="allFoldersExpanded ? '全部收起' : '全部展开'"
                class="inline-flex h-6 w-6 cursor-pointer items-center justify-center rounded-md text-slate-400 transition-colors hover:bg-slate-100 hover:text-slate-700 dark:hover:bg-white/[0.06] dark:hover:text-slate-200"
                @click="toggleExpandAllFolders"
              >
                <ChevronsUpDown class="h-3.5 w-3.5" />
              </button>
            </div>

            <!-- Quick Folder Filter -->
            <div
              v-if="folderTree.totalFolders > 6"
              class="shrink-0 border-b border-slate-200/80 px-2.5 py-2 dark:border-white/[0.06]"
            >
              <div class="relative">
                <Search
                  class="pointer-events-none absolute top-1/2 left-2.5 h-3.5 w-3.5 -translate-y-1/2 text-slate-400"
                />
                <input
                  v-model="folderSearch"
                  type="search"
                  placeholder="筛选文件夹..."
                  class="h-8 w-full rounded-lg border border-slate-200 bg-slate-50 pr-2.5 pl-8 text-xs text-slate-900 placeholder:text-slate-400 dark:border-white/[0.08] dark:bg-[#0F172A] dark:text-white dark:placeholder:text-slate-500"
                />
              </div>
            </div>

            <!-- Scrollable Folder List -->
            <div class="flex-1 space-y-0.5 overflow-y-auto p-2">
              <button
                type="button"
                :class="[
                  'flex w-full cursor-pointer items-center justify-between gap-2 rounded-lg px-2.5 py-2 text-left text-xs font-medium transition-colors',
                  selectedFolderKey === ALL_FOLDERS_KEY
                    ? 'bg-[#EC4899]/10 text-[#BE185D] ring-1 ring-inset ring-[#EC4899]/25 dark:bg-[#EC4899]/15 dark:text-[#F472B6] dark:ring-[#EC4899]/30'
                    : 'text-slate-700 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-white/[0.05]',
                ]"
                @click="selectedFolderKey = ALL_FOLDERS_KEY"
              >
                <span class="flex min-w-0 items-center gap-2">
                  <FolderOpen
                    :class="[
                      'h-4 w-4 shrink-0',
                      selectedFolderKey === ALL_FOLDERS_KEY
                        ? 'text-[#DB2777] dark:text-[#EC4899]'
                        : 'text-slate-400 dark:text-slate-500',
                    ]"
                  />
                  <span class="truncate">全部文件夹</span>
                </span>
                <span
                  class="shrink-0 rounded-full bg-slate-100 px-1.5 py-0.5 text-[10px] tabular-nums text-slate-600 dark:bg-white/[0.08] dark:text-slate-300"
                >
                  {{ filteredItems.length }}
                </span>
              </button>

              <div
                v-for="row in visibleFolderRows"
                :key="row.node.key"
                :style="{ paddingLeft: `${row.depth * 14}px` }"
              >
                <div
                  :class="[
                    'group flex items-center gap-1 rounded-lg px-1.5 py-1.5 text-xs transition-colors',
                    selectedFolderKey === row.node.key
                      ? 'bg-[#EC4899]/10 text-[#BE185D] ring-1 ring-inset ring-[#EC4899]/25 dark:bg-[#EC4899]/15 dark:text-[#F472B6] dark:ring-[#EC4899]/30'
                      : 'text-slate-700 hover:bg-slate-100 dark:text-slate-300 dark:hover:bg-white/[0.05]',
                  ]"
                >
                  <button
                    v-if="row.hasChildren"
                    type="button"
                    :aria-label="row.expanded ? '收起子文件夹' : '展开子文件夹'"
                    class="flex h-5 w-5 shrink-0 cursor-pointer items-center justify-center rounded text-slate-400 hover:text-slate-700 dark:hover:text-slate-200"
                    @click.stop="toggleFolderExpand(row.node.key)"
                  >
                    <ChevronRight
                      :class="[
                        'h-3.5 w-3.5 transition-transform duration-200',
                        row.expanded ? 'rotate-90' : 'rotate-0',
                      ]"
                    />
                  </button>
                  <span v-else-if="hasAnyParentFolder" class="h-5 w-5 shrink-0" />

                  <button
                    type="button"
                    :title="row.node.key === ROOT_FOLDER_KEY ? '源目录根路径' : row.node.key"
                    class="flex min-w-0 flex-1 cursor-pointer items-center justify-between gap-2 text-left"
                    @click="selectedFolderKey = row.node.key"
                  >
                    <span class="flex min-w-0 items-center gap-1.5">
                      <FolderOpen
                        v-if="selectedFolderKey === row.node.key || row.expanded"
                        :class="[
                          'h-3.5 w-3.5 shrink-0',
                          selectedFolderKey === row.node.key
                            ? 'text-[#DB2777] dark:text-[#EC4899]'
                            : 'text-amber-500/90 dark:text-amber-400/90',
                        ]"
                      />
                      <Folder
                        v-else
                        class="h-3.5 w-3.5 shrink-0 text-amber-500/80 dark:text-amber-400/80"
                      />
                      <span class="truncate font-medium">{{ row.node.name }}</span>
                    </span>

                    <span class="flex shrink-0 items-center gap-1.5">
                      <span
                        v-if="row.node.lowCount > 0"
                        :title="`${row.node.lowCount} 首准确率 <70%`"
                        class="h-1.5 w-1.5 rounded-full bg-red-500"
                      />
                      <span
                        v-else-if="row.node.warnCount > 0 || row.node.staleCount > 0"
                        :title="`${row.node.warnCount + row.node.staleCount} 首待复核或存在疑点`"
                        class="h-1.5 w-1.5 rounded-full bg-amber-500"
                      />
                      <span
                        v-else-if="row.node.auditedCount === row.node.totalCount && row.node.totalCount > 0"
                        title="全部高准确率通过"
                        class="h-1.5 w-1.5 rounded-full bg-emerald-500"
                      />
                      <span
                        class="rounded-full bg-slate-100 px-1.5 py-0.5 text-[10px] tabular-nums text-slate-500 dark:bg-white/[0.08] dark:text-slate-400"
                      >
                        {{ row.node.totalCount }}
                      </span>
                    </span>
                  </button>
                </div>
              </div>

              <p
                v-if="visibleFolderRows.length === 0 && folderSearch.trim()"
                class="px-3 py-6 text-center text-xs text-slate-400 dark:text-slate-500"
              >
                未找到匹配的文件夹
              </p>
            </div>
          </aside>

          <!-- Right Selected Folder Header + AuditTrackRows -->
          <div class="flex min-h-0 min-w-0 flex-col gap-3">
            <!-- Current Folder Summary Bar -->
            <div
              class="flex shrink-0 flex-wrap items-center justify-between gap-2 rounded-xl border border-slate-200 bg-white px-4 py-2.5 shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
            >
              <div class="flex min-w-0 flex-wrap items-center gap-1.5 text-xs">
                <FolderOpen class="h-4 w-4 shrink-0 text-[#DB2777] dark:text-[#EC4899]" />
                <template v-for="(seg, idx) in selectedFolderBreadcrumbs" :key="idx">
                  <ChevronRight
                    v-if="idx > 0"
                    class="h-3.5 w-3.5 shrink-0 text-slate-400 dark:text-slate-500"
                  />
                  <span
                    :class="
                      idx === selectedFolderBreadcrumbs.length - 1
                        ? 'font-semibold text-slate-900 dark:text-white'
                        : 'text-slate-500 dark:text-slate-400'
                    "
                  >
                    {{ seg }}
                  </span>
                </template>
                <span class="ml-1 text-slate-400 dark:text-slate-500">
                  · 共 {{ activeFolderSummary.total }} 首
                </span>
              </div>

              <div class="flex flex-wrap items-center gap-2">
                <span
                  v-if="
                    activeFolderSummary.auditedCount > 0 &&
                    activeFolderSummary.auditedCount < activeFolderSummary.total
                  "
                  class="rounded-full bg-slate-100 px-2 py-0.5 text-[11px] text-slate-600 dark:bg-white/[0.08] dark:text-slate-300"
                >
                  已核对 {{ activeFolderSummary.auditedCount }}/{{ activeFolderSummary.total }}
                </span>
                <span
                  v-if="activeFolderSummary.avgAccuracy !== null"
                  :class="[
                    'rounded-full px-2 py-0.5 text-[11px] font-semibold tabular-nums',
                    activeFolderSummary.avgAccuracy >= 90
                      ? 'bg-emerald-100 text-emerald-700 dark:bg-emerald-500/20 dark:text-emerald-300'
                      : activeFolderSummary.avgAccuracy >= 70
                        ? 'bg-amber-100 text-amber-800 dark:bg-amber-500/20 dark:text-amber-300'
                        : 'bg-red-100 text-red-700 dark:bg-red-500/20 dark:text-red-300',
                  ]"
                >
                  均分 {{ activeFolderSummary.avgAccuracy }}%
                </span>
                <span
                  v-if="activeFolderSummary.issueCount > 0"
                  class="rounded-full bg-amber-100 px-2 py-0.5 text-[11px] font-medium text-amber-800 dark:bg-amber-500/20 dark:text-amber-300"
                >
                  {{ activeFolderSummary.issueCount }} 首存疑
                </span>

                <button
                  v-if="visibleFolderTracks.length > 0"
                  type="button"
                  class="interactive-press inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-2.5 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-slate-200 dark:hover:bg-white/[0.06]"
                  @click="toggleCheckFolderTracks"
                >
                  <CheckSquare
                    v-if="allInFolderChecked"
                    class="h-3.5 w-3.5 text-[#DB2777] dark:text-[#EC4899]"
                  />
                  <Square v-else class="h-3.5 w-3.5 text-slate-400" />
                  <span>{{ allInFolderChecked ? '取消勾选' : '勾选本目录' }}</span>
                </button>

                <PopConfirm
                  v-if="selectedFolderKey !== ALL_FOLDERS_KEY && visibleFolderTracks.length > 0"
                  title="确认对当前目录执行 AI 核对？"
                  :description="`将对当前目录下的 ${visibleFolderTracks.length} 首曲目逐首调用 AI 核对文件名、全标签、封面与歌词。`"
                  confirm-text="核对此目录"
                  variant="primary"
                  placement="bottom-end"
                  :disabled="!aiConfigured"
                  @confirm="runBatchAudit(visibleFolderTracks.map((t) => t.id))"
                >
                  <button
                    type="button"
                    :disabled="!aiConfigured"
                    class="interactive-press inline-flex h-7 cursor-pointer items-center gap-1 rounded-lg border border-pink-200 bg-pink-50 px-2.5 text-xs font-medium text-[#BE185D] transition-colors hover:bg-pink-100 disabled:cursor-not-allowed disabled:opacity-40 dark:border-[#EC4899]/30 dark:bg-[#EC4899]/15 dark:text-pink-200 dark:hover:bg-[#EC4899]/25"
                  >
                    <Sparkles class="h-3 w-3" />
                    <span>核对此目录 ({{ visibleFolderTracks.length }})</span>
                  </button>
                </PopConfirm>
              </div>
            </div>

            <!-- Scrollable Tracks List -->
            <div
              class="min-h-0 flex-1 divide-y divide-slate-100 overflow-y-auto rounded-xl border border-slate-200 bg-white shadow-xs dark:divide-white/[0.06] dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
            >
              <AuditTrackRow
                v-for="track in visibleFolderTracks"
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
