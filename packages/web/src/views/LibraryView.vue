<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import {
  RefreshCw,
  Sparkles,
  FolderOutput,
  Undo2,
  Search,
  Loader2,
  FolderCog,
  Disc3,
  List,
  FolderTree,
} from 'lucide-vue-next';
import { SCRAPER_SOURCE_MAP, type ScraperSourceId } from '@sonictag/shared';
import { useLibraryStore } from '../stores/library';
import { useSettingsStore } from '../stores/settings';
import KpiStrip from '../components/KpiStrip.vue';
import TrackTable from '../components/TrackTable.vue';
import FolderTrackView from '../components/FolderTrackView.vue';
import TrackDetailPanel from '../components/TrackDetailPanel.vue';
import CustomSelect from '../components/ui/CustomSelect.vue';
import PopConfirm from '../components/ui/PopConfirm.vue';

const emit = defineEmits<{
  (e: 'open-settings'): void;
}>();

const library = useLibraryStore();
const settingsStore = useSettingsStore();

type LibraryViewMode = 'list' | 'folder';
const VIEW_MODE_KEY = 'sonictag_library_view_mode';
const viewMode = ref<LibraryViewMode>(
  typeof window !== 'undefined' && window.localStorage.getItem(VIEW_MODE_KEY) === 'folder'
    ? 'folder'
    : 'list'
);

function setViewMode(mode: LibraryViewMode) {
  viewMode.value = mode;
  try {
    window.localStorage.setItem(VIEW_MODE_KEY, mode);
  } catch {
    // ignore storage errors
  }
}

const sourceFilterOptions = computed(() => {
  const enabled = new Set(settingsStore.settings.enabledSources);
  const orderedEnabled = settingsStore.settings.sourcePriority.filter((id) =>
    enabled.has(id)
  );
  return [
    { label: '全部刮削源', value: 'all' },
    ...orderedEnabled.map((id) => ({
      label: SCRAPER_SOURCE_MAP[id]?.name || id,
      value: id,
    })),
  ];
});

let searchTimer: ReturnType<typeof setTimeout> | null = null;
watch([() => library.statusFilter, () => library.sourceFilter], () => {
  library.fetchTracks();
});
watch(
  () => library.searchQuery,
  () => {
    if (searchTimer) clearTimeout(searchTimer);
    searchTimer = setTimeout(() => library.fetchTracks(), 250);
  }
);

const checkedCount = computed(() => library.checkedIds.size);
const checkedOrganizableIds = computed(() =>
  library.tracks
    .filter(
      (t) =>
        library.checkedIds.has(t.id) &&
        t.status !== 'pending_scrape' &&
        Boolean(t.scrapedMeta || t.matchedSource)
    )
    .map((t) => t.id)
);
const checkedUndoableIds = computed(() =>
  library.tracks
    .filter((t) => library.checkedIds.has(t.id) && t.status === 'organized')
    .map((t) => t.id)
);

async function handleBatchScrape() {
  if (checkedCount.value > 0) {
    await library.scrapeAll([...library.checkedIds]);
    library.clearChecked();
  } else {
    await library.scrapeAll();
  }
}

async function handleBatchOrganize() {
  if (checkedCount.value > 0) {
    if (checkedOrganizableIds.value.length === 0) {
      library.pushToast('info', '已选曲目均尚未刮削，请先刮削后再整理');
      return;
    }
    await library.organizeAll(checkedOrganizableIds.value);
    library.clearChecked();
  } else {
    await library.organizeAll();
  }
}

async function handleBatchUndoOrganize() {
  if (checkedCount.value > 0) {
    if (checkedUndoableIds.value.length === 0) {
      library.pushToast('info', '已选曲目中暂无已整理的曲目');
      return;
    }
    await library.undoOrganizeAll(checkedUndoableIds.value);
    library.clearChecked();
  } else {
    await library.undoOrganizeAll();
  }
}
</script>

<template>
  <div class="flex h-full min-h-0 flex-col gap-5">
    <!-- Top Action Toolbar -->
    <div class="flex shrink-0 flex-wrap items-center justify-between gap-3">
      <div>
        <h2 class="text-xl font-semibold tracking-tight text-slate-900 dark:text-white">
          音乐曲库
        </h2>
        <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
          扫描源目录、多源智能刮削元数据，并按自定义模板整理曲库
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-2.5">
        <PopConfirm
          title="确认扫描源目录？"
          description="将增量扫描源目录中新增或变更的音频文件，并自动展开整轨 CUE。"
          confirm-text="开始扫描"
          variant="primary"
          :disabled="library.isBatchScanning"
          @confirm="library.scan()"
        >
          <button
            type="button"
            :disabled="library.isBatchScanning"
            class="inline-flex h-10 cursor-pointer items-center gap-2 rounded-lg border border-slate-200 bg-white px-3.5 text-sm font-medium text-slate-800 transition-colors hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-40 dark:border-white/[0.12] dark:bg-[#192134] dark:text-white dark:hover:bg-[#222D45]"
          >
            <RefreshCw
              :class="[
                'h-4 w-4',
                library.isBatchScanning
                  ? 'animate-spin text-[#DB2777] dark:text-[#EC4899]'
                  : 'text-slate-500 dark:text-slate-300',
              ]"
            />
            <span>{{ library.isBatchScanning ? '扫描中...' : '扫描' }}</span>
          </button>
        </PopConfirm>

        <PopConfirm
          :title="checkedCount > 0 ? `确认刮削已选的 ${checkedCount} 首曲目？` : `确认一键刮削 ${library.stats.pendingScrape} 首待刮削曲目？`"
          description="将按刮削源优先级自动匹配标签、专辑封面与歌词。"
          confirm-text="开始刮削"
          variant="primary"
          :disabled="checkedCount === 0 && library.stats.pendingScrape === 0"
          @confirm="handleBatchScrape"
        >
          <button
            type="button"
            :disabled="checkedCount === 0 && library.stats.pendingScrape === 0"
            class="inline-flex h-10 cursor-pointer items-center gap-2 rounded-lg bg-[#DB2777] px-3.5 text-sm font-medium text-white transition-colors hover:bg-[#BE185D] disabled:cursor-not-allowed disabled:opacity-40 dark:bg-[#EC4899] dark:text-black dark:hover:bg-[#F472B6]"
          >
            <Sparkles class="h-4 w-4" />
            <span>
              {{
                checkedCount > 0
                  ? `刮削已选 (${checkedCount})`
                  : `一键刮削 (${library.stats.pendingScrape})`
              }}
            </span>
          </button>
        </PopConfirm>

        <PopConfirm
          :title="
            checkedCount > 0
              ? `确认整理已选的 ${checkedOrganizableIds.length} 首曲目？`
              : `确认一键整理 ${library.stats.pendingOrganize} 首待整理曲目？`
          "
          description="将按当前整理模式与路径模板归档至整理目录并写入元数据。"
          confirm-text="开始整理"
          variant="info"
          :disabled="
            checkedCount > 0
              ? checkedOrganizableIds.length === 0
              : library.stats.pendingOrganize === 0
          "
          @confirm="handleBatchOrganize"
        >
          <button
            type="button"
            :disabled="
              checkedCount > 0
                ? checkedOrganizableIds.length === 0
                : library.stats.pendingOrganize === 0
            "
            class="inline-flex h-10 cursor-pointer items-center gap-2 rounded-lg bg-[#2563EB] px-3.5 text-sm font-medium text-white transition-colors hover:bg-[#1D4ED8] disabled:cursor-not-allowed disabled:opacity-40 dark:hover:bg-[#3B82F6]"
          >
            <FolderOutput class="h-4 w-4" />
            <span>
              {{
                checkedCount > 0
                  ? `整理已选 (${checkedOrganizableIds.length})`
                  : `一键整理 (${library.stats.pendingOrganize})`
              }}
            </span>
          </button>
        </PopConfirm>

        <PopConfirm
          v-if="
            checkedUndoableIds.length > 0 ||
            (checkedCount === 0 &&
              library.statusFilter === 'organized' &&
              library.stats.organized > 0)
          "
          :title="
            checkedCount > 0
              ? `确认撤销已选的 ${checkedUndoableIds.length} 首已整理曲目？`
              : `确认一键撤销全部 ${library.stats.organized} 首已整理曲目？`
          "
          description="将清理整理目录中的对应产物（移动模式将还原至源目录）并回到待整理状态。"
          confirm-text="确认撤销"
          variant="warning"
          @confirm="handleBatchUndoOrganize"
        >
          <button
            type="button"
            class="inline-flex h-10 cursor-pointer items-center gap-2 rounded-lg border border-amber-300 bg-amber-50 px-3.5 text-sm font-medium text-amber-800 transition-colors hover:bg-amber-100 disabled:cursor-not-allowed disabled:opacity-40 dark:border-amber-500/35 dark:bg-amber-500/15 dark:text-amber-200 dark:hover:bg-amber-500/25"
          >
            <Undo2 class="h-4 w-4" />
            <span>
              {{
                checkedCount > 0
                  ? `撤销已选 (${checkedUndoableIds.length})`
                  : `一键撤销 (${library.stats.organized})`
              }}
            </span>
          </button>
        </PopConfirm>
      </div>
    </div>

    <!-- KPI Strip -->
    <div class="shrink-0">
      <KpiStrip
        :stats="library.stats"
        :active-status="library.statusFilter"
        @select="(s) => (library.statusFilter = s)"
      />
    </div>

    <!-- Search & Filter Bar -->
    <div class="flex shrink-0 flex-wrap items-center gap-3">
      <div class="relative min-w-[220px] flex-1">
        <Search
          class="pointer-events-none absolute top-1/2 left-3 h-4 w-4 -translate-y-1/2 text-slate-400"
        />
        <input
          v-model="library.searchQuery"
          type="search"
          placeholder="搜索歌名、歌手、专辑或文件名..."
          class="h-10 w-full rounded-lg border border-slate-200 bg-white pr-3 pl-9 text-sm text-slate-900 placeholder:text-slate-400 dark:border-white/[0.1] dark:bg-[#192134] dark:text-white dark:placeholder:text-slate-500"
        />
      </div>

      <CustomSelect
        :model-value="library.sourceFilter"
        :options="sourceFilterOptions"
        aria-label="按刮削源筛选"
        class="w-44"
        @update:model-value="(v) => (library.sourceFilter = v as ScraperSourceId | 'all')"
      />

      <!-- View Mode Switcher: List vs Folder -->
      <div
        role="radiogroup"
        aria-label="曲库视图切换"
        class="inline-flex h-10 items-center rounded-lg border border-slate-200 bg-white p-1 dark:border-white/[0.1] dark:bg-[#192134]"
      >
        <button
          type="button"
          role="radio"
          :aria-checked="viewMode === 'list'"
          title="列表视图"
          :class="[
            'interactive-press inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-2.5 text-xs font-medium transition-colors',
            viewMode === 'list'
              ? 'bg-[#EC4899]/12 text-[#BE185D] dark:bg-[#EC4899]/20 dark:text-[#F472B6]'
              : 'text-slate-500 hover:text-slate-900 dark:text-slate-400 dark:hover:text-white',
          ]"
          @click="setViewMode('list')"
        >
          <List class="h-3.5 w-3.5" />
          <span>列表</span>
        </button>
        <button
          type="button"
          role="radio"
          :aria-checked="viewMode === 'folder'"
          title="按文件夹分类视图"
          :class="[
            'interactive-press inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-md px-2.5 text-xs font-medium transition-colors',
            viewMode === 'folder'
              ? 'bg-[#EC4899]/12 text-[#BE185D] dark:bg-[#EC4899]/20 dark:text-[#F472B6]'
              : 'text-slate-500 hover:text-slate-900 dark:text-slate-400 dark:hover:text-white',
          ]"
          @click="setViewMode('folder')"
        >
          <FolderTree class="h-3.5 w-3.5" />
          <span>文件夹</span>
        </button>
      </div>
    </div>

    <!-- Setup Callout if Source Directory is not configured -->
    <div
      v-if="settingsStore.loaded && !settingsStore.settings.sourceDir"
      class="flex flex-1 flex-col items-center justify-center rounded-2xl border border-dashed border-slate-300 bg-white/80 px-6 py-14 text-center dark:border-white/[0.14] dark:bg-[#192134]/60"
    >
      <div
        class="flex h-12 w-12 items-center justify-center rounded-2xl bg-pink-50 text-[#DB2777] dark:bg-[#EC4899]/15 dark:text-[#EC4899]"
      >
        <FolderCog class="h-6 w-6" />
      </div>
      <h3 class="mt-4 text-base font-semibold text-slate-900 dark:text-white">
        尚未配置源目录与整理目录
      </h3>
      <p class="mt-1.5 max-w-md text-xs leading-relaxed text-slate-500 dark:text-slate-400">
        请先前往系统设置配置待扫描的音乐源目录和整理输出目录，然后即可开始扫描、多源刮削与自动归档。
      </p>
      <button
        type="button"
        class="mt-5 inline-flex h-10 cursor-pointer items-center gap-2 rounded-lg bg-[#DB2777] px-5 text-sm font-medium text-white transition-colors hover:bg-[#BE185D] dark:bg-[#EC4899] dark:text-black dark:hover:bg-[#F472B6]"
        @click="emit('open-settings')"
      >
        前往系统设置
      </button>
    </div>

    <!-- Main Split Layout: Local Scrollable Table + Local Scrollable Detail Panel -->
    <div
      v-else
      :class="[
        'relative grid min-h-0 flex-1 gap-5',
        library.selectedTrack ? 'xl:grid-cols-[minmax(0,1fr)_400px]' : 'grid-cols-1',
      ]"
    >
      <div class="flex min-h-0 min-w-0 flex-col">
        <div
          v-if="library.loading && library.tracks.length === 0"
          class="flex flex-1 items-center justify-center rounded-xl border border-slate-200 bg-white py-16 text-sm text-slate-500 dark:border-white/[0.08] dark:bg-[#192134] dark:text-slate-400"
        >
          <Loader2 class="mr-2 h-4 w-4 animate-spin text-[#DB2777] dark:text-[#EC4899]" />
          正在加载音乐曲库...
        </div>

        <div
          v-else-if="library.tracks.length === 0"
          class="flex flex-1 flex-col items-center justify-center rounded-xl border border-slate-200 bg-white px-6 py-16 text-center dark:border-white/[0.08] dark:bg-[#192134]"
        >
          <Disc3 class="h-9 w-9 text-slate-300 dark:text-slate-600" />
          <p class="mt-3 text-sm font-medium text-slate-700 dark:text-slate-200">
            当前筛选条件下暂无曲目
          </p>
          <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">
            点击右上角「扫描」以发现源目录中的音频文件
          </p>
        </div>

        <FolderTrackView v-else-if="viewMode === 'folder'" :tracks="library.tracks" />
        <TrackTable v-else :tracks="library.tracks" />
      </div>

      <Transition name="drawer-right">
        <TrackDetailPanel
          v-if="library.selectedTrack"
          :track="library.selectedTrack"
          @close="library.selectedTrackId = null"
        />
      </Transition>
    </div>
  </div>
</template>
