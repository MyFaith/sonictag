<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import {
  Disc3,
  Sparkles,
  FolderOutput,
  Undo2,
  Loader2,
  AlertTriangle,
  CheckCircle2,
  Clock,
  ChevronLeft,
  ChevronRight,
  ArrowUpDown,
  ArrowUp,
  ArrowDown,
} from 'lucide-vue-next';
import {
  SCRAPER_SOURCE_MAP,
  type ScrapeFieldsConfig,
  type TrackRecord,
} from '@sonictag/shared';
import { useLibraryStore } from '../stores/library';
import { useSettingsStore } from '../stores/settings';
import CustomCheckbox from './ui/CustomCheckbox.vue';
import CustomSelect from './ui/CustomSelect.vue';
import PopConfirm from './ui/PopConfirm.vue';

const props = defineProps<{
  tracks: TrackRecord[];
}>();

const library = useLibraryStore();
const settingsStore = useSettingsStore();

const currentPage = ref(1);
const pageSize = ref(20);
const brokenCovers = ref<Set<string>>(new Set());

interface HoveredCoverState {
  url: string;
  album: string;
  x: number;
  y: number;
}

const hoveredCover = ref<HoveredCoverState | null>(null);
const COVER_PREVIEW_SIZE = 224;
const COVER_PREVIEW_OFFSET_X = 18;
const COVER_PREVIEW_MARGIN = 12;

function showCoverPreview(track: TrackRecord, e: MouseEvent) {
  const meta = displayMeta(track);
  if (!meta.coverUrl || brokenCovers.value.has(meta.coverUrl)) {
    hoveredCover.value = null;
    return;
  }
  hoveredCover.value = {
    url: meta.coverUrl,
    album: meta.album,
    x: e.clientX,
    y: e.clientY,
  };
}

function moveCoverPreview(e: MouseEvent) {
  if (!hoveredCover.value) return;
  hoveredCover.value = {
    ...hoveredCover.value,
    x: e.clientX,
    y: e.clientY,
  };
}

function hideCoverPreview() {
  if (hoveredCover.value) {
    hoveredCover.value = null;
  }
}

const hoveredCoverStyle = computed(() => {
  const cur = hoveredCover.value;
  if (!cur) return {};
  const vw = window.innerWidth;
  const vh = window.innerHeight;
  const maxLeft = Math.max(COVER_PREVIEW_MARGIN, vw - COVER_PREVIEW_SIZE - COVER_PREVIEW_MARGIN);
  const left = Math.min(cur.x + COVER_PREVIEW_OFFSET_X, maxLeft);
  const idealTop = cur.y - COVER_PREVIEW_SIZE / 2;
  const top = Math.max(
    COVER_PREVIEW_MARGIN,
    Math.min(idealTop, vh - COVER_PREVIEW_SIZE - COVER_PREVIEW_MARGIN)
  );
  return {
    left: `${Math.round(left)}px`,
    top: `${Math.round(top)}px`,
    width: `${COVER_PREVIEW_SIZE}px`,
    height: `${COVER_PREVIEW_SIZE}px`,
  };
});

watch([currentPage, pageSize, () => props.tracks.length], () => {
  hideCoverPreview();
});

const pageSizeOptions = [
  { label: '15 条/页', value: 15 },
  { label: '20 条/页', value: 20 },
  { label: '50 条/页', value: 50 },
  { label: '100 条/页', value: 100 },
];

type SortKey = 'title' | 'album' | 'status' | 'coverage' | 'source' | 'format' | 'createdAt';
type SortDir = 'asc' | 'desc';

const sortKey = ref<SortKey | null>(null);
const sortDir = ref<SortDir>('asc');

const STATUS_SORT_ORDER: Record<TrackRecord['status'], number> = {
  pending_scrape: 1,
  pending_organize: 2,
  error: 3,
  organized: 4,
};

function toggleSort(key: SortKey) {
  if (sortKey.value !== key) {
    sortKey.value = key;
    sortDir.value = 'asc';
  } else if (sortDir.value === 'asc') {
    sortDir.value = 'desc';
  } else {
    sortKey.value = null;
    sortDir.value = 'asc';
  }
  currentPage.value = 1;
}

const sortedTracks = computed(() => {
  if (!sortKey.value) return props.tracks;
  const key = sortKey.value;
  const dir = sortDir.value === 'asc' ? 1 : -1;

  return [...props.tracks].sort((a, b) => {
    let cmp = 0;
    switch (key) {
      case 'title': {
        const ma = displayMeta(a);
        const mb = displayMeta(b);
        cmp = ma.title.localeCompare(mb.title, 'zh-CN', { numeric: true });
        if (cmp === 0) {
          cmp = ma.artist.localeCompare(mb.artist, 'zh-CN', { numeric: true });
        }
        break;
      }
      case 'album': {
        const ma = displayMeta(a);
        const mb = displayMeta(b);
        cmp = ma.album.localeCompare(mb.album, 'zh-CN', { numeric: true });
        if (cmp === 0) {
          cmp = (ma.year || 0) - (mb.year || 0);
        }
        break;
      }
      case 'status': {
        cmp = (STATUS_SORT_ORDER[a.status] ?? 9) - (STATUS_SORT_ORDER[b.status] ?? 9);
        break;
      }
      case 'coverage': {
        const ca = getTrackFieldStatuses(a).filter((f) => f.filled).length;
        const cb = getTrackFieldStatuses(b).filter((f) => f.filled).length;
        cmp = ca - cb;
        break;
      }
      case 'source': {
        const sa = a.matchedSource
          ? SCRAPER_SOURCE_MAP[a.matchedSource]?.name || a.matchedSource
          : '';
        const sb = b.matchedSource
          ? SCRAPER_SOURCE_MAP[b.matchedSource]?.name || b.matchedSource
          : '';
        cmp = sa.localeCompare(sb, 'zh-CN');
        break;
      }
      case 'format': {
        const fa = a.originalMeta.format || a.ext.replace('.', '').toUpperCase();
        const fb = b.originalMeta.format || b.ext.replace('.', '').toUpperCase();
        cmp = fa.localeCompare(fb, 'en');
        if (cmp === 0) {
          cmp = (displayMeta(a).duration || 0) - (displayMeta(b).duration || 0);
        }
        break;
      }
      case 'createdAt': {
        cmp = new Date(a.createdAt).getTime() - new Date(b.createdAt).getTime();
        break;
      }
    }
    if (cmp !== 0) return cmp * dir;
    return a.fileName.localeCompare(b.fileName, 'zh-CN', { numeric: true });
  });
});

const totalPages = computed(() =>
  Math.max(1, Math.ceil(sortedTracks.value.length / pageSize.value))
);

const pageNumbers = computed<Array<number | 'ellipsis-left' | 'ellipsis-right'>>(() => {
  const total = totalPages.value;
  const cur = currentPage.value;
  if (total <= 7) {
    return Array.from({ length: total }, (_, i) => i + 1);
  }
  const pages: Array<number | 'ellipsis-left' | 'ellipsis-right'> = [1];
  const start = Math.max(2, cur - 1);
  const end = Math.min(total - 1, cur + 1);

  if (start > 2) pages.push('ellipsis-left');
  for (let p = start; p <= end; p++) {
    pages.push(p);
  }
  if (end < total - 1) pages.push('ellipsis-right');
  pages.push(total);
  return pages;
});

watch(
  () => [sortedTracks.value.length, pageSize.value],
  () => {
    if (currentPage.value > totalPages.value) {
      currentPage.value = totalPages.value;
    }
  }
);

const pagedTracks = computed(() => {
  const start = (currentPage.value - 1) * pageSize.value;
  return sortedTracks.value.slice(start, start + pageSize.value);
});

const allPageChecked = computed(
  () =>
    pagedTracks.value.length > 0 &&
    pagedTracks.value.every((t) => library.checkedIds.has(t.id))
);

const somePageChecked = computed(
  () =>
    !allPageChecked.value &&
    pagedTracks.value.some((t) => library.checkedIds.has(t.id))
);

function togglePageChecked() {
  const next = new Set(library.checkedIds);
  if (allPageChecked.value) {
    for (const t of pagedTracks.value) next.delete(t.id);
  } else {
    for (const t of pagedTracks.value) next.add(t.id);
  }
  library.checkedIds = next;
}

function markCoverBroken(url: string) {
  const next = new Set(brokenCovers.value);
  next.add(url);
  brokenCovers.value = next;
}

function displayMeta(track: TrackRecord) {
  return {
    title: track.scrapedMeta?.title || track.originalMeta.title || track.fileName,
    artist: track.scrapedMeta?.artist || track.originalMeta.artist || '未知艺术家',
    album: track.scrapedMeta?.album || track.originalMeta.album || '未知专辑',
    year: track.scrapedMeta?.year || track.originalMeta.year,
    coverUrl: track.scrapedMeta?.coverUrl || track.originalMeta.coverUrl,
    duration: track.scrapedMeta?.duration || track.originalMeta.duration,
  };
}

function formatDuration(sec?: number): string {
  if (!sec || sec <= 0) return '--:--';
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return `${m}:${String(s).padStart(2, '0')}`;
}

function formatCreatedDate(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '—';
  const y = d.getFullYear();
  const m = String(d.getMonth() + 1).padStart(2, '0');
  const day = String(d.getDate()).padStart(2, '0');
  return `${y}-${m}-${day}`;
}

function formatCreatedTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '';
  const hh = String(d.getHours()).padStart(2, '0');
  const mm = String(d.getMinutes()).padStart(2, '0');
  const ss = String(d.getSeconds()).padStart(2, '0');
  return `${hh}:${mm}:${ss}`;
}

function formatFullDateTime(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return '—';
  return d.toLocaleString('zh-CN', { hour12: false });
}

const SCRAPE_FIELD_DEFS: Array<{
  key: keyof ScrapeFieldsConfig;
  shortLabel: string;
  fullLabel: string;
}> = [
  { key: 'title', shortLabel: '标题', fullLabel: '歌曲标题' },
  { key: 'artist', shortLabel: '歌手', fullLabel: '艺术家' },
  { key: 'albumArtist', shortLabel: '专艺', fullLabel: '专辑艺术家' },
  { key: 'album', shortLabel: '专辑', fullLabel: '专辑名' },
  { key: 'year', shortLabel: '年份', fullLabel: '发行年份' },
  { key: 'trackNumber', shortLabel: '音轨', fullLabel: '音轨号' },
  { key: 'discNumber', shortLabel: '碟号', fullLabel: '碟片号' },
  { key: 'genre', shortLabel: '流派', fullLabel: '流派' },
  { key: 'cover', shortLabel: '封面', fullLabel: '专辑封面' },
  { key: 'lyrics', shortLabel: '歌词', fullLabel: '歌词' },
];

const enabledFieldDefs = computed(() =>
  SCRAPE_FIELD_DEFS.filter((f) => settingsStore.settings.scrapeFields?.[f.key] !== false)
);

const enabledFieldsKey = computed(() =>
  enabledFieldDefs.value.map((f) => f.key).join(',')
);

function getTrackFieldStatuses(track: TrackRecord) {
  const meta = track.scrapedMeta;
  return enabledFieldDefs.value.map((def) => {
    if (!meta) {
      return {
        ...def,
        filled: false,
        tooltip: `${def.fullLabel}：尚未刮削`,
      };
    }
    let val: string | null = null;
    switch (def.key) {
      case 'title':
        val = meta.title?.trim() || null;
        break;
      case 'artist':
        val = meta.artist?.trim() || null;
        break;
      case 'albumArtist':
        val = meta.albumArtist?.trim() || null;
        break;
      case 'album':
        val = meta.album?.trim() || null;
        break;
      case 'year':
        val = meta.year ? String(meta.year) : null;
        break;
      case 'trackNumber':
        val = meta.trackNumber ? String(meta.trackNumber) : null;
        break;
      case 'discNumber':
        val = meta.discNumber ? String(meta.discNumber) : null;
        break;
      case 'genre':
        val = meta.genre?.trim() || null;
        break;
      case 'cover':
        val = meta.coverUrl?.trim() ? '已获取封面' : null;
        break;
      case 'lyrics':
        val = meta.lyrics?.trim() ? `已获取 (${meta.lyrics.trim().length} 字)` : null;
        break;
    }
    return {
      ...def,
      filled: Boolean(val),
      tooltip: val ? `${def.fullLabel}：${val}` : `${def.fullLabel}：未刮削到`,
    };
  });
}

function statusBadge(status: TrackRecord['status']) {
  switch (status) {
    case 'pending_scrape':
      return {
        label: '待刮削',
        cls: 'bg-pink-50 text-pink-700 ring-1 ring-pink-200 dark:bg-[#EC4899]/15 dark:text-pink-300 dark:ring-[#EC4899]/30',
        icon: Sparkles,
      };
    case 'pending_organize':
      return {
        label: '待整理',
        cls: 'bg-blue-50 text-blue-700 ring-1 ring-blue-200 dark:bg-[#2563EB]/20 dark:text-blue-300 dark:ring-[#2563EB]/40',
        icon: Clock,
      };
    case 'organized':
      return {
        label: '已整理',
        cls: 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200 dark:bg-emerald-500/15 dark:text-emerald-300 dark:ring-emerald-500/30',
        icon: CheckCircle2,
      };
    default:
      return {
        label: '异常',
        cls: 'bg-red-50 text-red-700 ring-1 ring-red-200 dark:bg-red-500/15 dark:text-red-300 dark:ring-red-500/30',
        icon: AlertTriangle,
      };
  }
}
</script>

<template>
  <div
    class="flex h-full min-h-0 flex-col overflow-hidden rounded-xl border border-slate-200 bg-white shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
  >
    <!-- Locally Scrollable Table -->
    <div class="min-h-0 flex-1 overflow-auto" @scroll="hideCoverPreview">
      <table class="w-full border-collapse text-left text-sm">
        <thead class="sticky top-0 z-10">
          <tr
            class="border-b border-slate-200 bg-slate-50 text-xs font-medium uppercase tracking-wider text-slate-500 dark:border-white/[0.08] dark:bg-[#121A2C] dark:text-slate-400"
          >
            <th class="w-12 px-4 py-3.5">
              <CustomCheckbox
                :model-value="allPageChecked"
                :indeterminate="somePageChecked"
                aria-label="全选当前页曲目"
                @change="togglePageChecked()"
              />
            </th>
            <th class="min-w-[180px] px-4 py-3.5 whitespace-nowrap">
              <button
                type="button"
                class="inline-flex cursor-pointer items-center gap-1 uppercase transition-colors hover:text-slate-900 dark:hover:text-white"
                :class="sortKey === 'title' ? 'text-[#DB2777] dark:text-[#EC4899]' : ''"
                @click="toggleSort('title')"
              >
                <span>曲目 / 艺术家</span>
                <ArrowUp v-if="sortKey === 'title' && sortDir === 'asc'" class="h-3.5 w-3.5" />
                <ArrowDown v-else-if="sortKey === 'title' && sortDir === 'desc'" class="h-3.5 w-3.5" />
                <ArrowUpDown v-else class="h-3 w-3 opacity-45" />
              </button>
            </th>
            <th class="hidden min-w-[96px] px-4 py-3.5 whitespace-nowrap md:table-cell">
              <button
                type="button"
                class="inline-flex cursor-pointer items-center gap-1 uppercase transition-colors hover:text-slate-900 dark:hover:text-white"
                :class="sortKey === 'album' ? 'text-[#DB2777] dark:text-[#EC4899]' : ''"
                @click="toggleSort('album')"
              >
                <span>专辑</span>
                <ArrowUp v-if="sortKey === 'album' && sortDir === 'asc'" class="h-3.5 w-3.5" />
                <ArrowDown v-else-if="sortKey === 'album' && sortDir === 'desc'" class="h-3.5 w-3.5" />
                <ArrowUpDown v-else class="h-3 w-3 opacity-45" />
              </button>
            </th>
            <th class="px-4 py-3.5 whitespace-nowrap">
              <button
                type="button"
                class="inline-flex cursor-pointer items-center gap-1 uppercase transition-colors hover:text-slate-900 dark:hover:text-white"
                :class="sortKey === 'status' ? 'text-[#DB2777] dark:text-[#EC4899]' : ''"
                @click="toggleSort('status')"
              >
                <span>状态</span>
                <ArrowUp v-if="sortKey === 'status' && sortDir === 'asc'" class="h-3.5 w-3.5" />
                <ArrowDown v-else-if="sortKey === 'status' && sortDir === 'desc'" class="h-3.5 w-3.5" />
                <ArrowUpDown v-else class="h-3 w-3 opacity-45" />
              </button>
            </th>
            <th class="hidden min-w-[236px] px-4 py-3.5 whitespace-nowrap lg:table-cell">
              <button
                type="button"
                class="inline-flex cursor-pointer items-center gap-1 uppercase transition-colors hover:text-slate-900 dark:hover:text-white"
                :class="sortKey === 'coverage' ? 'text-[#DB2777] dark:text-[#EC4899]' : ''"
                @click="toggleSort('coverage')"
              >
                <span>刮削情况</span>
                <ArrowUp v-if="sortKey === 'coverage' && sortDir === 'asc'" class="h-3.5 w-3.5" />
                <ArrowDown v-else-if="sortKey === 'coverage' && sortDir === 'desc'" class="h-3.5 w-3.5" />
                <ArrowUpDown v-else class="h-3 w-3 opacity-45" />
              </button>
            </th>
            <th class="hidden px-4 py-3.5 whitespace-nowrap xl:table-cell">
              <button
                type="button"
                class="inline-flex cursor-pointer items-center gap-1 uppercase transition-colors hover:text-slate-900 dark:hover:text-white"
                :class="sortKey === 'source' ? 'text-[#DB2777] dark:text-[#EC4899]' : ''"
                @click="toggleSort('source')"
              >
                <span>刮削源</span>
                <ArrowUp v-if="sortKey === 'source' && sortDir === 'asc'" class="h-3.5 w-3.5" />
                <ArrowDown v-else-if="sortKey === 'source' && sortDir === 'desc'" class="h-3.5 w-3.5" />
                <ArrowUpDown v-else class="h-3 w-3 opacity-45" />
              </button>
            </th>
            <th class="hidden px-4 py-3.5 whitespace-nowrap 2xl:table-cell">
              <button
                type="button"
                class="inline-flex cursor-pointer items-center gap-1 uppercase transition-colors hover:text-slate-900 dark:hover:text-white"
                :class="sortKey === 'format' ? 'text-[#DB2777] dark:text-[#EC4899]' : ''"
                @click="toggleSort('format')"
              >
                <span>规格</span>
                <ArrowUp v-if="sortKey === 'format' && sortDir === 'asc'" class="h-3.5 w-3.5" />
                <ArrowDown v-else-if="sortKey === 'format' && sortDir === 'desc'" class="h-3.5 w-3.5" />
                <ArrowUpDown v-else class="h-3 w-3 opacity-45" />
              </button>
            </th>
            <th class="hidden px-4 py-3.5 whitespace-nowrap lg:table-cell">
              <button
                type="button"
                class="inline-flex cursor-pointer items-center gap-1 uppercase transition-colors hover:text-slate-900 dark:hover:text-white"
                :class="sortKey === 'createdAt' ? 'text-[#DB2777] dark:text-[#EC4899]' : ''"
                @click="toggleSort('createdAt')"
              >
                <span>入库时间</span>
                <ArrowUp v-if="sortKey === 'createdAt' && sortDir === 'asc'" class="h-3.5 w-3.5" />
                <ArrowDown v-else-if="sortKey === 'createdAt' && sortDir === 'desc'" class="h-3.5 w-3.5" />
                <ArrowUpDown v-else class="h-3 w-3 opacity-45" />
              </button>
            </th>
            <th class="px-4 py-3.5 text-right">操作</th>
          </tr>
        </thead>
        <tbody class="divide-y divide-slate-100 dark:divide-white/[0.06]">
          <tr
            v-for="track in pagedTracks"
            :key="track.id"
            v-memo="[
              track.updatedAt,
              track.status,
              track.matchedSource,
              library.selectedTrackId === track.id,
              library.checkedIds.has(track.id),
              library.isTrackScraping(track.id),
              library.isTrackOrganizing(track.id),
              library.busyAction === `undo:${track.id}`,
              brokenCovers.size,
              enabledFieldsKey,
            ]"
            :class="[
              'cursor-pointer transition-colors duration-150',
              library.selectedTrackId === track.id
                ? 'bg-pink-50/70 dark:bg-[#EC4899]/10'
                : 'hover:bg-slate-50 dark:hover:bg-white/[0.03]',
            ]"
            @click="library.selectedTrackId = track.id"
          >
            <td class="px-4 py-3.5" @click.stop>
              <CustomCheckbox
                :model-value="library.checkedIds.has(track.id)"
                :aria-label="`选择 ${track.fileName}`"
                @change="library.toggleChecked(track.id)"
              />
            </td>

            <!-- Cover + Title + Artist -->
            <td class="px-4 py-3.5">
              <div class="flex items-center gap-3.5">
                <div
                  :class="[
                    'flex h-10 w-10 shrink-0 items-center justify-center overflow-hidden rounded-lg border border-slate-200 bg-slate-100 transition-all duration-150 dark:border-white/[0.08] dark:bg-[#0F172A]',
                    displayMeta(track).coverUrl && !brokenCovers.has(displayMeta(track).coverUrl!)
                      ? 'cursor-zoom-in hover:border-[#DB2777]/60 dark:hover:border-[#EC4899]/60'
                      : '',
                  ]"
                  @mouseenter="showCoverPreview(track, $event)"
                  @mousemove="moveCoverPreview($event)"
                  @mouseleave="hideCoverPreview"
                >
                  <img
                    v-if="
                      displayMeta(track).coverUrl &&
                      !brokenCovers.has(displayMeta(track).coverUrl!)
                    "
                    :src="displayMeta(track).coverUrl"
                    :alt="displayMeta(track).album"
                    loading="lazy"
                    class="h-full w-full object-cover"
                    @error="markCoverBroken(displayMeta(track).coverUrl!)"
                  />
                  <Disc3
                    v-else
                    class="h-5 w-5 text-slate-400 dark:text-slate-500"
                    aria-hidden="true"
                  />
                </div>
                <div class="min-w-0">
                  <div class="flex items-center gap-1.5">
                    <p class="truncate font-medium text-slate-900 dark:text-white">
                      {{ displayMeta(track).title }}
                    </p>
                    <span
                      v-if="track.originalMeta.cue"
                      title="来自整轨音频 + CUE 索引，整理时将自动无损分轨（不改动原始整轨文件）"
                      class="shrink-0 rounded bg-violet-50 px-1.5 py-0.5 text-[10px] font-medium text-violet-700 ring-1 ring-violet-200/80 dark:bg-violet-500/15 dark:text-violet-300 dark:ring-violet-500/30"
                    >
                      CUE
                    </span>
                  </div>
                  <p class="truncate text-xs text-slate-500 dark:text-slate-400">
                    {{ displayMeta(track).artist }}
                  </p>
                </div>
              </div>
            </td>

            <!-- Album -->
            <td class="hidden max-w-[200px] px-4 py-3.5 md:table-cell">
              <p class="truncate text-slate-700 dark:text-slate-200">
                {{ displayMeta(track).album }}
              </p>
              <p class="mt-0.5 truncate text-xs text-slate-400 dark:text-slate-500">
                {{ displayMeta(track).year || '—' }}
              </p>
            </td>

            <!-- Status -->
            <td class="px-4 py-3.5 whitespace-nowrap">
              <span
                v-if="library.isTrackScraping(track.id)"
                class="inline-flex items-center gap-1 rounded-full bg-pink-100 px-2.5 py-0.5 text-xs font-medium text-pink-700 ring-1 ring-pink-300 dark:bg-[#EC4899]/20 dark:text-pink-200 dark:ring-[#EC4899]/40"
              >
                <Loader2 class="h-3 w-3 animate-spin" />
                刮削中
              </span>
              <span
                v-else-if="library.isTrackOrganizing(track.id)"
                class="inline-flex items-center gap-1 rounded-full bg-blue-100 px-2.5 py-0.5 text-xs font-medium text-blue-700 ring-1 ring-blue-300 dark:bg-[#2563EB]/25 dark:text-blue-200 dark:ring-[#2563EB]/40"
              >
                <Loader2 class="h-3 w-3 animate-spin" />
                整理中
              </span>
              <span
                v-else
                :class="[
                  'inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 text-xs font-medium',
                  statusBadge(track.status).cls,
                ]"
              >
                <component
                  :is="statusBadge(track.status).icon"
                  class="h-3 w-3"
                  aria-hidden="true"
                />
                {{ statusBadge(track.status).label }}
              </span>
            </td>

            <!-- Scrape Fields Coverage -->
            <td class="hidden min-w-[236px] max-w-[320px] px-4 py-3.5 lg:table-cell">
              <div class="flex flex-wrap gap-1.5">
                <span
                  v-for="field in getTrackFieldStatuses(track)"
                  :key="field.key"
                  :title="field.tooltip"
                  :class="[
                    'inline-flex shrink-0 items-center rounded-md px-2 py-1 text-[11px] leading-none font-medium whitespace-nowrap transition-colors',
                    field.filled
                      ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/80 dark:bg-emerald-500/15 dark:text-emerald-300 dark:ring-emerald-500/25'
                      : 'bg-slate-100/90 text-slate-400 dark:bg-white/[0.04] dark:text-slate-500',
                  ]"
                >
                  {{ field.shortLabel }}
                </span>
              </div>
            </td>

            <!-- Matched Source -->
            <td class="hidden px-4 py-3.5 whitespace-nowrap xl:table-cell">
              <span
                v-if="track.matchedSource"
                class="inline-flex items-center gap-1.5 rounded-md bg-slate-100 px-2 py-0.5 text-xs text-slate-700 dark:bg-white/[0.05] dark:text-slate-200"
              >
                <span
                  class="h-1.5 w-1.5 rounded-full"
                  :style="{
                    backgroundColor:
                      SCRAPER_SOURCE_MAP[track.matchedSource]?.accentColor || '#EC4899',
                  }"
                />
                {{ SCRAPER_SOURCE_MAP[track.matchedSource]?.name || track.matchedSource }}
              </span>
              <span v-else class="text-xs text-slate-400 dark:text-slate-500">未刮削</span>
            </td>

            <!-- Format / Duration -->
            <td class="hidden px-4 py-3.5 whitespace-nowrap 2xl:table-cell">
              <div class="font-mono-code text-xs text-slate-700 dark:text-slate-300">
                {{ track.originalMeta.format || track.ext.replace('.', '').toUpperCase() }}
              </div>
              <div class="mt-0.5 text-xs tabular-nums text-slate-400 dark:text-slate-500">
                {{ formatDuration(displayMeta(track).duration) }}
              </div>
            </td>

            <!-- Ingested / Detected Time -->
            <td
              :title="`入库检测时间：${formatFullDateTime(track.createdAt)}`"
              class="hidden px-4 py-3.5 whitespace-nowrap lg:table-cell"
            >
              <div class="font-mono-code text-xs tabular-nums text-slate-700 dark:text-slate-300">
                {{ formatCreatedDate(track.createdAt) }}
              </div>
              <div class="mt-0.5 font-mono-code text-[11px] tabular-nums text-slate-400 dark:text-slate-500">
                {{ formatCreatedTime(track.createdAt) }}
              </div>
            </td>

            <!-- Row Quick Actions -->
            <td class="px-4 py-3.5 text-right whitespace-nowrap" @click.stop>
              <div class="inline-flex items-center gap-1.5">
                <!-- Pending Scrape (or unscraped error): Scrape button -->
                <PopConfirm
                  v-if="
                    track.status === 'pending_scrape' ||
                    (track.status === 'error' && !track.scrapedMeta && !track.matchedSource)
                  "
                  title="确认刮削此曲目？"
                  :description="`将搜索匹配「${displayMeta(track).title}」的元数据、封面与歌词。`"
                  confirm-text="开始刮削"
                  variant="primary"
                  placement="bottom-end"
                  :disabled="library.isTrackBusy(track.id)"
                  @confirm="library.scrapeOne(track.id)"
                >
                  <button
                    type="button"
                    :title="library.isTrackScraping(track.id) ? '正在刮削中...' : '刮削此曲目'"
                    :disabled="library.isTrackBusy(track.id)"
                    class="inline-flex h-8 cursor-pointer items-center gap-1 rounded-lg border border-pink-200 bg-pink-50 px-2.5 text-xs font-medium text-pink-700 transition-colors hover:border-pink-300 hover:bg-pink-100 disabled:cursor-not-allowed disabled:opacity-40 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-pink-300 dark:hover:border-[#EC4899]/50 dark:hover:bg-[#EC4899]/15"
                  >
                    <Loader2
                      v-if="library.isTrackScraping(track.id)"
                      class="h-3.5 w-3.5 animate-spin"
                    />
                    <Sparkles v-else class="h-3.5 w-3.5" />
                    <span>{{ library.isTrackScraping(track.id) ? '刮削中' : '刮削' }}</span>
                  </button>
                </PopConfirm>

                <!-- Pending Organize (or scraped error): Organize button -->
                <PopConfirm
                  v-else-if="track.status !== 'organized'"
                  title="确认整理此曲目？"
                  :description="`将按当前策略整理「${displayMeta(track).title}」至目标目录。`"
                  confirm-text="立即整理"
                  variant="info"
                  placement="bottom-end"
                  :disabled="
                    library.isTrackBusy(track.id) ||
                    (Boolean(track.originalMeta.cue) && !settingsStore.hasFfmpeg)
                  "
                  @confirm="library.organizeOne(track.id)"
                >
                  <button
                    type="button"
                    :title="
                      Boolean(track.originalMeta.cue) && !settingsStore.hasFfmpeg
                        ? '未检测到 FFmpeg，单文件整轨 CUE 分轨整理功能不可用'
                        : library.isTrackOrganizing(track.id)
                          ? '正在整理中...'
                          : '整理此曲目'
                    "
                    :disabled="
                      library.isTrackBusy(track.id) ||
                      (Boolean(track.originalMeta.cue) && !settingsStore.hasFfmpeg)
                    "
                    class="inline-flex h-8 cursor-pointer items-center gap-1 rounded-lg border border-blue-200 bg-blue-50 px-2.5 text-xs font-medium text-blue-700 transition-colors hover:border-blue-300 hover:bg-blue-100 disabled:cursor-not-allowed disabled:opacity-40 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-blue-300 dark:hover:border-[#2563EB]/50 dark:hover:bg-[#2563EB]/20"
                  >
                    <Loader2
                      v-if="library.isTrackOrganizing(track.id)"
                      class="h-3.5 w-3.5 animate-spin"
                    />
                    <FolderOutput v-else class="h-3.5 w-3.5" />
                    <span>{{ library.isTrackOrganizing(track.id) ? '整理中' : '整理' }}</span>
                  </button>
                </PopConfirm>

                <!-- Organized: Undo button -->
                <PopConfirm
                  v-else
                  title="确认撤销整理？"
                  description="将删除整理目录中生成的文件（移动模式将还原回源目录），并恢复为待整理状态。"
                  confirm-text="确认撤销"
                  variant="warning"
                  placement="bottom-end"
                  :disabled="
                    library.isTrackBusy(track.id) ||
                    library.busyAction === `undo:${track.id}`
                  "
                  @confirm="library.undoOrganizeOne(track.id)"
                >
                  <button
                    type="button"
                    title="撤销已整理的文件并回到待整理状态"
                    :disabled="
                      library.isTrackBusy(track.id) ||
                      library.busyAction === `undo:${track.id}`
                    "
                    class="inline-flex h-8 cursor-pointer items-center gap-1 rounded-lg border border-amber-200 bg-amber-50 px-2.5 text-xs font-medium text-amber-700 transition-colors hover:border-amber-300 hover:bg-amber-100 disabled:cursor-not-allowed disabled:opacity-40 dark:border-amber-500/25 dark:bg-amber-500/10 dark:text-amber-300 dark:hover:border-amber-500/40 dark:hover:bg-amber-500/20"
                  >
                    <Loader2
                      v-if="library.busyAction === `undo:${track.id}`"
                      class="h-3.5 w-3.5 animate-spin"
                    />
                    <Undo2 v-else class="h-3.5 w-3.5" />
                    <span>{{ library.busyAction === `undo:${track.id}` ? '撤销中' : '撤销' }}</span>
                  </button>
                </PopConfirm>
              </div>
            </td>
          </tr>
        </tbody>
      </table>
    </div>

    <!-- Bottom Pagination Bar -->
    <div
      class="flex shrink-0 flex-wrap items-center justify-between gap-3 border-t border-slate-200 bg-slate-50/90 px-5 py-3 text-xs text-slate-600 dark:border-white/[0.08] dark:bg-[#121A2C] dark:text-slate-400"
    >
      <div class="flex items-center gap-3">
        <span class="tabular-nums">
          共 <strong class="text-slate-900 dark:text-white">{{ tracks.length }}</strong> 首，第
          <strong class="text-slate-900 dark:text-white">{{ currentPage }}</strong> /
          {{ totalPages }} 页
        </span>
        <CustomSelect
          :model-value="pageSize"
          :options="pageSizeOptions"
          size="sm"
          placement="top"
          aria-label="每页显示数量"
          class="w-28"
          @update:model-value="(v) => (pageSize = Number(v))"
        />
      </div>

      <div class="flex items-center gap-1.5">
        <button
          type="button"
          :disabled="currentPage <= 1"
          aria-label="上一页"
          class="inline-flex h-7 cursor-pointer items-center gap-1 rounded-md border border-slate-200 bg-white px-2 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-40 dark:border-white/[0.1] dark:bg-[#192134] dark:text-slate-200 dark:hover:bg-white/[0.08]"
          @click="currentPage--"
        >
          <ChevronLeft class="h-3.5 w-3.5" />
          <span class="hidden sm:inline">上一页</span>
        </button>

        <template v-for="item in pageNumbers" :key="item">
          <span
            v-if="typeof item !== 'number'"
            class="inline-flex h-7 w-6 items-center justify-center text-xs text-slate-400 select-none dark:text-slate-500"
          >
            …
          </span>
          <button
            v-else
            type="button"
            :aria-current="currentPage === item ? 'page' : undefined"
            :class="[
              'inline-flex h-7 min-w-7 cursor-pointer items-center justify-center rounded-md px-2 text-xs font-medium tabular-nums transition-colors',
              currentPage === item
                ? 'bg-[#DB2777] text-white shadow-xs dark:bg-[#EC4899] dark:text-black'
                : 'border border-slate-200 bg-white text-slate-700 hover:bg-slate-100 dark:border-white/[0.1] dark:bg-[#192134] dark:text-slate-200 dark:hover:bg-white/[0.08]',
            ]"
            @click="currentPage = item"
          >
            {{ item }}
          </button>
        </template>

        <button
          type="button"
          :disabled="currentPage >= totalPages"
          aria-label="下一页"
          class="inline-flex h-7 cursor-pointer items-center gap-1 rounded-md border border-slate-200 bg-white px-2 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-40 dark:border-white/[0.1] dark:bg-[#192134] dark:text-slate-200 dark:hover:bg-white/[0.08]"
          @click="currentPage++"
        >
          <span class="hidden sm:inline">下一页</span>
          <ChevronRight class="h-3.5 w-3.5" />
        </button>
      </div>
    </div>

    <!-- Hover Cover Zoom Preview (expands rightward from cursor) -->
    <Teleport to="body">
      <Transition
        enter-active-class="transition duration-260 ease-[cubic-bezier(0.34,1.56,0.64,1)]"
        enter-from-class="opacity-0 scale-75 -translate-x-2"
        enter-to-class="opacity-100 scale-100 translate-x-0"
        leave-active-class="transition duration-130 ease-in"
        leave-from-class="opacity-100 scale-100 translate-x-0"
        leave-to-class="opacity-0 scale-90 -translate-x-1"
      >
        <div
          v-if="hoveredCover"
          :style="hoveredCoverStyle"
          class="pointer-events-none fixed z-[70] origin-left overflow-hidden rounded-xl border border-slate-200/90 bg-white p-1 shadow-2xl ring-1 ring-black/[0.06] dark:border-white/[0.14] dark:bg-[#192134] dark:shadow-black/60 dark:ring-white/[0.06]"
        >
          <img
            :src="hoveredCover.url"
            :alt="hoveredCover.album"
            class="h-full w-full rounded-lg object-cover"
          />
        </div>
      </Transition>
    </Teleport>
  </div>
</template>
