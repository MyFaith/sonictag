<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import {
  Folder,
  FolderOpen,
  FolderTree,
  ChevronRight,
  Search,
  ChevronsUpDown,
  CheckSquare,
  Square,
} from 'lucide-vue-next';
import type { TrackRecord } from '@sonictag/shared';
import { useLibraryStore } from '../stores/library';
import TrackTable from './TrackTable.vue';

const ROOT_FOLDER_KEY = '__root__';
const ALL_FOLDERS_KEY = '__all__';

interface FolderNode {
  key: string;
  name: string;
  children: FolderNode[];
  directCount: number;
  totalCount: number;
  pendingScrape: number;
  pendingOrganize: number;
  organized: number;
  error: number;
}

interface FlatFolderRow {
  node: FolderNode;
  depth: number;
  hasChildren: boolean;
  expanded: boolean;
}

const props = defineProps<{
  tracks: TrackRecord[];
}>();

const library = useLibraryStore();

const selectedFolderKey = ref<string>(ALL_FOLDERS_KEY);
const folderSearch = ref('');
const expandedKeys = ref<Set<string>>(new Set());
const hasInitializedExpand = ref(false);

function extractFolderPath(relativePath: string): string {
  const normalized = (relativePath || '').replace(/\\/g, '/').replace(/^\/+/, '');
  const lastSlash = normalized.lastIndexOf('/');
  if (lastSlash <= 0) {
    return ROOT_FOLDER_KEY;
  }
  return normalized.slice(0, lastSlash);
}

const folderTree = computed<{ roots: FolderNode[]; totalFolders: number }>(() => {
  const nodeMap = new Map<string, FolderNode>();

  function ensureNode(key: string, name: string): FolderNode {
    let node = nodeMap.get(key);
    if (!node) {
      node = {
        key,
        name,
        children: [],
        directCount: 0,
        totalCount: 0,
        pendingScrape: 0,
        pendingOrganize: 0,
        organized: 0,
        error: 0,
      };
      nodeMap.set(key, node);
    }
    return node;
  }

  function addStatusCount(node: FolderNode, track: TrackRecord) {
    node.totalCount += 1;
    if (track.status === 'pending_scrape') node.pendingScrape += 1;
    else if (track.status === 'pending_organize') node.pendingOrganize += 1;
    else if (track.status === 'organized') node.organized += 1;
    else if (track.status === 'error') node.error += 1;
  }

  const topLevelKeys = new Set<string>();

  for (const track of props.tracks) {
    const folderPath = extractFolderPath(track.relativePath);
    if (folderPath === ROOT_FOLDER_KEY) {
      const rootNode = ensureNode(ROOT_FOLDER_KEY, '根目录');
      rootNode.directCount += 1;
      addStatusCount(rootNode, track);
      topLevelKeys.add(ROOT_FOLDER_KEY);
      continue;
    }

    const segments = folderPath.split('/').filter(Boolean);
    let currentKey = '';
    let parentNode: FolderNode | null = null;

    for (let i = 0; i < segments.length; i++) {
      const seg = segments[i];
      currentKey = currentKey ? `${currentKey}/${seg}` : seg;
      const node = ensureNode(currentKey, seg);
      addStatusCount(node, track);
      if (i === segments.length - 1) {
        node.directCount += 1;
      }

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

  function sortNodes(nodes: FolderNode[]) {
    nodes.sort((a, b) => {
      if (a.key === ROOT_FOLDER_KEY) return -1;
      if (b.key === ROOT_FOLDER_KEY) return 1;
      return a.name.localeCompare(b.name, 'zh-CN', { numeric: true });
    });
    for (const n of nodes) {
      if (n.children.length > 0) {
        sortNodes(n.children);
      }
    }
  }

  const roots = [...topLevelKeys]
    .map((k) => nodeMap.get(k)!)
    .filter(Boolean);
  sortNodes(roots);

  return {
    roots,
    totalFolders: nodeMap.size,
  };
});

// Expand top-level parent folders automatically on first load
watch(
  () => folderTree.value.roots,
  (roots) => {
    if (!hasInitializedExpand.value && roots.length > 0) {
      const next = new Set<string>();
      for (const r of roots) {
        if (r.children.length > 0) {
          next.add(r.key);
        }
      }
      expandedKeys.value = next;
      hasInitializedExpand.value = true;
    }

    // If selected folder disappeared due to filtering, fall back to all
    if (selectedFolderKey.value !== ALL_FOLDERS_KEY) {
      const exists = findNodeByKey(roots, selectedFolderKey.value);
      if (!exists) {
        selectedFolderKey.value = ALL_FOLDERS_KEY;
      }
    }
  },
  { immediate: true }
);

function findNodeByKey(nodes: FolderNode[], key: string): FolderNode | null {
  for (const n of nodes) {
    if (n.key === key) return n;
    const found = findNodeByKey(n.children, key);
    if (found) return found;
  }
  return null;
}

const hasAnyParentFolder = computed(() =>
  folderTree.value.roots.some((r) => r.children.length > 0)
);

const allExpanded = computed(() => {
  const parentKeys: string[] = [];
  function collect(nodes: FolderNode[]) {
    for (const n of nodes) {
      if (n.children.length > 0) {
        parentKeys.push(n.key);
        collect(n.children);
      }
    }
  }
  collect(folderTree.value.roots);
  return parentKeys.length > 0 && parentKeys.every((k) => expandedKeys.value.has(k));
});

function toggleExpandAll() {
  if (allExpanded.value) {
    expandedKeys.value = new Set();
    return;
  }
  const next = new Set<string>();
  function collect(nodes: FolderNode[]) {
    for (const n of nodes) {
      if (n.children.length > 0) {
        next.add(n.key);
        collect(n.children);
      }
    }
  }
  collect(folderTree.value.roots);
  expandedKeys.value = next;
}

function toggleExpand(key: string) {
  const next = new Set(expandedKeys.value);
  if (next.has(key)) next.delete(key);
  else next.add(key);
  expandedKeys.value = next;
}

const visibleFolderRows = computed<FlatFolderRow[]>(() => {
  const q = folderSearch.value.trim().toLowerCase();
  const rows: FlatFolderRow[] = [];

  if (q) {
    // When searching folders, show flat matching list with full path context
    function searchWalk(nodes: FolderNode[]) {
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
        if (n.children.length > 0) {
          searchWalk(n.children);
        }
      }
    }
    searchWalk(folderTree.value.roots);
    return rows;
  }

  function walk(nodes: FolderNode[], depth: number) {
    for (const n of nodes) {
      const hasChildren = n.children.length > 0;
      const expanded = hasChildren && expandedKeys.value.has(n.key);
      rows.push({ node: n, depth, hasChildren, expanded });
      if (expanded) {
        walk(n.children, depth + 1);
      }
    }
  }

  walk(folderTree.value.roots, 0);
  return rows;
});

const selectedFolderNode = computed<FolderNode | null>(() => {
  if (selectedFolderKey.value === ALL_FOLDERS_KEY) return null;
  return findNodeByKey(folderTree.value.roots, selectedFolderKey.value);
});

const filteredFolderTracks = computed<TrackRecord[]>(() => {
  const key = selectedFolderKey.value;
  if (key === ALL_FOLDERS_KEY) {
    return props.tracks;
  }
  return props.tracks.filter((track) => {
    const folderPath = extractFolderPath(track.relativePath);
    if (key === ROOT_FOLDER_KEY) {
      return folderPath === ROOT_FOLDER_KEY;
    }
    return folderPath === key || folderPath.startsWith(`${key}/`);
  });
});

const selectedFolderBreadcrumbs = computed<string[]>(() => {
  if (selectedFolderKey.value === ALL_FOLDERS_KEY) return ['全部文件夹'];
  if (selectedFolderKey.value === ROOT_FOLDER_KEY) return ['根目录'];
  return selectedFolderKey.value.split('/');
});

const allInFolderChecked = computed(
  () =>
    filteredFolderTracks.value.length > 0 &&
    filteredFolderTracks.value.every((t) => library.checkedIds.has(t.id))
);

function toggleCheckFolderTracks() {
  const ids = filteredFolderTracks.value.map((t) => t.id);
  const next = new Set(library.checkedIds);
  if (allInFolderChecked.value) {
    for (const id of ids) next.delete(id);
  } else {
    for (const id of ids) next.add(id);
  }
  library.checkedIds = next;
}
</script>

<template>
  <div
    :class="[
      'grid min-h-0 flex-1 grid-cols-1 gap-4',
      library.selectedTrack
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
          :title="allExpanded ? '全部收起' : '全部展开'"
          class="inline-flex h-6 w-6 cursor-pointer items-center justify-center rounded-md text-slate-400 transition-colors hover:bg-slate-100 hover:text-slate-700 dark:hover:bg-white/[0.06] dark:hover:text-slate-200"
          @click="toggleExpandAll"
        >
          <ChevronsUpDown class="h-3.5 w-3.5" />
        </button>
      </div>

      <!-- Quick Folder Filter (when there are multiple folders) -->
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
        <!-- All Folders Item -->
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
            {{ tracks.length }}
          </span>
        </button>

        <!-- Tree Rows -->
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
              @click.stop="toggleExpand(row.node.key)"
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
                  v-if="row.node.pendingScrape > 0"
                  :title="`待刮削 ${row.node.pendingScrape} 首`"
                  class="h-1.5 w-1.5 rounded-full bg-amber-500"
                />
                <span
                  v-else-if="row.node.pendingOrganize > 0"
                  :title="`待整理 ${row.node.pendingOrganize} 首`"
                  class="h-1.5 w-1.5 rounded-full bg-blue-500"
                />
                <span
                  v-else-if="row.node.error > 0"
                  :title="`异常 ${row.node.error} 首`"
                  class="h-1.5 w-1.5 rounded-full bg-red-500"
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

    <!-- Right Selected Folder Header + TrackTable -->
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
            · 共 {{ filteredFolderTracks.length }} 首
          </span>
        </div>

        <div class="flex items-center gap-2">
          <template v-if="selectedFolderNode">
            <span
              v-if="selectedFolderNode.pendingScrape > 0"
              class="rounded-full bg-amber-50 px-2 py-0.5 text-[11px] font-medium text-amber-700 dark:bg-amber-500/15 dark:text-amber-300"
            >
              待刮削 {{ selectedFolderNode.pendingScrape }}
            </span>
            <span
              v-if="selectedFolderNode.pendingOrganize > 0"
              class="rounded-full bg-blue-50 px-2 py-0.5 text-[11px] font-medium text-blue-700 dark:bg-blue-500/15 dark:text-blue-300"
            >
              待整理 {{ selectedFolderNode.pendingOrganize }}
            </span>
            <span
              v-if="selectedFolderNode.organized > 0"
              class="rounded-full bg-emerald-50 px-2 py-0.5 text-[11px] font-medium text-emerald-700 dark:bg-emerald-500/15 dark:text-emerald-300"
            >
              已整理 {{ selectedFolderNode.organized }}
            </span>
          </template>

          <button
            v-if="filteredFolderTracks.length > 0"
            type="button"
            class="interactive-press inline-flex h-7 cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-2.5 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-slate-200 dark:hover:bg-white/[0.06]"
            @click="toggleCheckFolderTracks"
          >
            <CheckSquare
              v-if="allInFolderChecked"
              class="h-3.5 w-3.5 text-[#DB2777] dark:text-[#EC4899]"
            />
            <Square v-else class="h-3.5 w-3.5 text-slate-400" />
            <span>{{ allInFolderChecked ? '取消勾选本目录' : '勾选本目录全部' }}</span>
          </button>
        </div>
      </div>

      <!-- Reuse full-featured TrackTable for the active folder -->
      <TrackTable :tracks="filteredFolderTracks" />
    </div>
  </div>
</template>
