<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue';
import {
  X,
  Disc3,
  Sparkles,
  FolderOutput,
  Undo2,
  Save,
  Check,
  Loader2,
  FileAudio,
  AlertCircle,
} from 'lucide-vue-next';
import {
  renderPathTemplate,
  SCRAPER_SOURCE_MAP,
  type TrackRecord,
} from '@sonictag/shared';
import { useLibraryStore } from '../stores/library';
import { useSettingsStore } from '../stores/settings';
import TrackActionModal from './TrackActionModal.vue';
import PopConfirm from './ui/PopConfirm.vue';
import MetaFieldInput, { type MetaFieldSuggestion } from './ui/MetaFieldInput.vue';

const props = defineProps<{
  track: TrackRecord;
}>();

const emit = defineEmits<{
  (e: 'close'): void;
}>();

const library = useLibraryStore();
const settingsStore = useSettingsStore();

const activeSubTab = ref<'meta' | 'candidates' | 'lyrics'>('meta');
const actionModalOpen = ref(false);
const actionModalMode = ref<'scrape' | 'organize'>('scrape');

function openActionModal(mode: 'scrape' | 'organize') {
  actionModalMode.value = mode;
  actionModalOpen.value = true;
}

const form = reactive({
  title: '',
  artist: '',
  albumArtist: '',
  album: '',
  year: '',
  trackNumber: '',
  discNumber: '',
  genre: '',
  coverUrl: '',
});

type EditableMetaKey =
  | 'title'
  | 'artist'
  | 'albumArtist'
  | 'album'
  | 'year'
  | 'trackNumber'
  | 'discNumber'
  | 'genre';

function buildFieldSuggestions(key: EditableMetaKey): MetaFieldSuggestion[] {
  const seen = new Set<string>();
  const list: MetaFieldSuggestion[] = [];

  for (const cand of props.track.candidates || []) {
    const raw = cand[key];
    if (raw === undefined || raw === null || raw === '') continue;
    const val = String(raw).trim();
    if (!val || seen.has(val)) continue;
    seen.add(val);
    const info = SCRAPER_SOURCE_MAP[cand.sourceId];
    list.push({
      value: val,
      sourceLabel: info?.name || cand.sourceId,
      accentColor: info?.accentColor,
      score: cand.score,
    });
  }

  const origRaw = props.track.originalMeta?.[key];
  if (origRaw !== undefined && origRaw !== null && origRaw !== '') {
    const origVal = String(origRaw).trim();
    if (origVal && !seen.has(origVal)) {
      seen.add(origVal);
      list.push({
        value: origVal,
        sourceLabel: '原始标签',
      });
    }
  }

  return list;
}

const fieldSuggestions = computed(() => ({
  title: buildFieldSuggestions('title'),
  artist: buildFieldSuggestions('artist'),
  albumArtist: buildFieldSuggestions('albumArtist'),
  album: buildFieldSuggestions('album'),
  year: buildFieldSuggestions('year'),
  genre: buildFieldSuggestions('genre'),
  trackNumber: buildFieldSuggestions('trackNumber'),
  discNumber: buildFieldSuggestions('discNumber'),
}));

interface CoverSuggestion extends MetaFieldSuggestion {
  album?: string;
}

const coverSuggestions = computed<CoverSuggestion[]>(() => {
  const seen = new Set<string>();
  const list: CoverSuggestion[] = [];

  for (const cand of props.track.candidates || []) {
    const url = cand.coverUrl?.trim();
    if (!url || seen.has(url)) continue;
    seen.add(url);
    const info = SCRAPER_SOURCE_MAP[cand.sourceId];
    list.push({
      value: url,
      sourceLabel: info?.name || cand.sourceId,
      accentColor: info?.accentColor,
      score: cand.score,
      album: cand.album,
    });
  }

  const origCover = props.track.originalMeta?.coverUrl?.trim();
  if (origCover && !seen.has(origCover)) {
    seen.add(origCover);
    list.push({
      value: origCover,
      sourceLabel: '原始标签',
      album: props.track.originalMeta.album,
    });
  }

  return list;
});

watch(
  () => props.track,
  (t) => {
    const m = t.scrapedMeta || t.originalMeta;
    form.title = m.title || '';
    form.artist = m.artist || '';
    form.albumArtist = m.albumArtist || '';
    form.album = m.album || '';
    form.year = m.year ? String(m.year) : '';
    form.trackNumber = m.trackNumber ? String(m.trackNumber) : '';
    form.discNumber = m.discNumber ? String(m.discNumber) : '';
    form.genre = m.genre || '';
    form.coverUrl = m.coverUrl || '';
  },
  { immediate: true }
);

const previewPath = computed(() => {
  return renderPathTemplate(
    settingsStore.settings.pathTemplate,
    {
      title: form.title || props.track.fileName,
      artist: form.artist || undefined,
      albumArtist: form.albumArtist || undefined,
      album: form.album || undefined,
      year: form.year ? parseInt(form.year, 10) || undefined : undefined,
      trackNumber: form.trackNumber
        ? parseInt(form.trackNumber, 10) || undefined
        : undefined,
      discNumber: form.discNumber
        ? parseInt(form.discNumber, 10) || undefined
        : undefined,
      genre: form.genre || undefined,
    },
    props.track.ext
  ).relativePath;
});

const coverUrl = computed(() => form.coverUrl.trim() || undefined);
const coverError = ref(false);
const brokenCandidateCovers = ref<Set<string>>(new Set());

watch(coverUrl, () => {
  coverError.value = false;
});

function markCandidateCoverBroken(url: string) {
  const next = new Set(brokenCandidateCovers.value);
  next.add(url);
  brokenCandidateCovers.value = next;
}
const lyrics = computed(
  () => props.track.scrapedMeta?.lyrics || props.track.originalMeta.lyrics
);

async function handleSaveMeta() {
  await library.saveManualMetadata(props.track.id, {
    title: form.title.trim() || undefined,
    artist: form.artist.trim() || undefined,
    albumArtist: form.albumArtist.trim() || undefined,
    album: form.album.trim() || undefined,
    year: form.year ? parseInt(form.year, 10) || undefined : undefined,
    trackNumber: form.trackNumber ? parseInt(form.trackNumber, 10) || undefined : undefined,
    discNumber: form.discNumber ? parseInt(form.discNumber, 10) || undefined : undefined,
    genre: form.genre.trim() || undefined,
    coverUrl: form.coverUrl.trim() || undefined,
  });
}

function formatBytes(bytes: number): string {
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(2)} MB`;
}
</script>

<template>
  <aside
    class="flex h-full flex-col overflow-hidden rounded-xl border border-slate-200 bg-white shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
    aria-label="曲目详情面板"
  >
    <!-- Header -->
    <div
      class="flex items-start justify-between gap-3 border-b border-slate-200 p-4 dark:border-white/[0.08]"
    >
      <div class="flex min-w-0 items-center gap-3">
        <div
          class="flex h-14 w-14 shrink-0 items-center justify-center overflow-hidden rounded-xl border border-slate-200 bg-slate-100 dark:border-white/[0.1] dark:bg-[#0F172A]"
        >
          <img
            v-if="coverUrl && !coverError"
            :src="coverUrl"
            :alt="form.album || track.fileName"
            class="h-full w-full object-cover"
            @error="coverError = true"
          />
          <Disc3 v-else class="h-7 w-7 text-slate-400 dark:text-slate-500" />
        </div>
        <div class="min-w-0">
          <h2 class="truncate text-base font-semibold text-slate-900 dark:text-white">
            {{ form.title || track.fileName }}
          </h2>
          <p class="truncate text-xs text-slate-500 dark:text-slate-400">
            {{ form.artist || '未知艺术家' }} · {{ form.album || '未知专辑' }}
          </p>
          <div class="mt-1 flex flex-wrap items-center gap-2 text-[11px] text-slate-500 dark:text-slate-400">
            <span
              class="font-mono-code rounded bg-slate-100 px-1.5 py-0.5 text-slate-700 dark:bg-white/[0.06] dark:text-slate-300"
            >
              {{ track.originalMeta.format || track.ext.replace('.', '').toUpperCase() }}
            </span>
            <span>{{ formatBytes(track.fileSize) }}</span>
            <span v-if="track.originalMeta.bitrate">{{ track.originalMeta.bitrate }} kbps</span>
          </div>
        </div>
      </div>
      <button
        type="button"
        aria-label="关闭详情面板"
        class="cursor-pointer rounded-lg p-1.5 text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-white/[0.06] dark:hover:text-white"
        @click="emit('close')"
      >
        <X class="h-4.5 w-4.5" />
      </button>
    </div>

    <!-- Error notice -->
    <div
      v-if="track.lastError"
      class="mx-4 mt-3 flex items-start gap-2 rounded-lg border border-red-200 bg-red-50 p-2.5 text-xs text-red-700 dark:border-red-500/30 dark:bg-red-500/10 dark:text-red-200"
    >
      <AlertCircle class="mt-0.5 h-4 w-4 shrink-0 text-red-500 dark:text-red-400" />
      <span>{{ track.lastError }}</span>
    </div>

    <!-- Sub-tabs -->
    <div class="flex border-b border-slate-200 px-4 pt-3 dark:border-white/[0.08]">
      <button
        type="button"
        :class="[
          'cursor-pointer border-b-2 px-3 pb-2.5 text-xs font-medium transition-colors',
          activeSubTab === 'meta'
            ? 'border-[#DB2777] text-slate-900 dark:border-[#EC4899] dark:text-white'
            : 'border-transparent text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200',
        ]"
        @click="activeSubTab = 'meta'"
      >
        元数据编辑
      </button>
      <button
        type="button"
        :class="[
          'cursor-pointer border-b-2 px-3 pb-2.5 text-xs font-medium transition-colors',
          activeSubTab === 'candidates'
            ? 'border-[#DB2777] text-slate-900 dark:border-[#EC4899] dark:text-white'
            : 'border-transparent text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200',
        ]"
        @click="activeSubTab = 'candidates'"
      >
        多源候选 ({{ track.candidates.length }})
      </button>
      <button
        type="button"
        :class="[
          'cursor-pointer border-b-2 px-3 pb-2.5 text-xs font-medium transition-colors',
          activeSubTab === 'lyrics'
            ? 'border-[#DB2777] text-slate-900 dark:border-[#EC4899] dark:text-white'
            : 'border-transparent text-slate-500 hover:text-slate-800 dark:text-slate-400 dark:hover:text-slate-200',
        ]"
        @click="activeSubTab = 'lyrics'"
      >
        歌词预览
      </button>
    </div>

    <!-- Scrollable Body -->
    <div class="flex-1 overflow-y-auto p-4">
      <Transition name="tab-fade" mode="out-in">
        <div :key="activeSubTab" class="space-y-4">
      <!-- Tab 1: Metadata -->
      <template v-if="activeSubTab === 'meta'">
        <div
          class="rounded-lg border border-slate-200 bg-slate-50 p-3 text-xs dark:border-white/[0.06] dark:bg-[#0F172A]/70"
        >
          <div class="flex items-center gap-1.5 text-slate-500 dark:text-slate-400">
            <FileAudio class="h-3.5 w-3.5 text-slate-400 dark:text-slate-500" />
            <span>源文件路径</span>
          </div>
          <p class="font-mono-code mt-1 break-all text-slate-700 dark:text-slate-300">
            {{ track.relativePath }}
          </p>
          <div class="mt-2.5 flex items-center gap-1.5 text-slate-500 dark:text-slate-400">
            <FolderOutput class="h-3.5 w-3.5 text-[#2563EB] dark:text-[#3B82F6]" />
            <span>整理目标预览</span>
          </div>
          <p class="font-mono-code mt-1 break-all text-blue-700 dark:text-blue-300">
            {{ previewPath }}
          </p>
        </div>

        <div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
          <MetaFieldInput
            v-model="form.title"
            label="歌曲标题"
            :suggestions="fieldSuggestions.title"
            class="sm:col-span-2"
          />
          <MetaFieldInput
            v-model="form.artist"
            label="艺术家"
            :suggestions="fieldSuggestions.artist"
          />
          <MetaFieldInput
            v-model="form.albumArtist"
            label="专辑艺术家"
            :suggestions="fieldSuggestions.albumArtist"
          />
          <MetaFieldInput
            v-model="form.album"
            label="专辑名"
            :suggestions="fieldSuggestions.album"
            class="sm:col-span-2"
          />
          <MetaFieldInput
            v-model="form.year"
            label="发行年份"
            type="number"
            :suggestions="fieldSuggestions.year"
          />
          <MetaFieldInput
            v-model="form.genre"
            label="流派"
            :suggestions="fieldSuggestions.genre"
          />
          <MetaFieldInput
            v-model="form.trackNumber"
            label="音轨号"
            type="number"
            :suggestions="fieldSuggestions.trackNumber"
          />
          <MetaFieldInput
            v-model="form.discNumber"
            label="碟片号"
            type="number"
            :suggestions="fieldSuggestions.discNumber"
          />

          <div class="sm:col-span-2">
            <div class="mb-1.5 flex items-center justify-between">
              <span class="block text-xs font-medium text-slate-600 dark:text-slate-400">
                专辑封面
              </span>
              <span
                v-if="coverSuggestions.length > 0"
                class="text-[10px] text-slate-400 dark:text-slate-500"
              >
                {{ coverSuggestions.length }} 个可选（点击缩略图切换）
              </span>
            </div>

            <div
              v-if="coverSuggestions.length > 0"
              class="mb-2 flex flex-wrap gap-2"
            >
              <button
                v-for="(item, idx) in coverSuggestions"
                :key="`${item.value}-${idx}`"
                type="button"
                :title="`${item.sourceLabel}${item.score !== undefined ? ` (${item.score}%)` : ''}${item.album ? ` · ${item.album}` : ''}`"
                :class="[
                  'group relative h-14 w-14 shrink-0 cursor-pointer overflow-hidden rounded-lg border bg-slate-100 transition-all dark:bg-[#0F172A]',
                  form.coverUrl.trim() === item.value
                    ? 'border-[#DB2777] ring-2 ring-[#DB2777]/35 dark:border-[#EC4899] dark:ring-[#EC4899]/40'
                    : 'border-slate-200 hover:border-slate-400 dark:border-white/[0.1] dark:hover:border-white/[0.25]',
                ]"
                @click="form.coverUrl = item.value"
              >
                <img
                  v-if="!brokenCandidateCovers.has(item.value)"
                  :src="item.value"
                  :alt="item.sourceLabel"
                  loading="lazy"
                  class="h-full w-full object-cover"
                  @error="markCandidateCoverBroken(item.value)"
                />
                <div
                  v-else
                  class="flex h-full w-full items-center justify-center text-slate-400 dark:text-slate-500"
                >
                  <Disc3 class="h-5 w-5" />
                </div>

                <span
                  class="absolute inset-x-0 bottom-0 flex items-center justify-center gap-1 bg-black/65 px-1 py-0.5 text-[9px] font-medium text-white backdrop-blur-[1px]"
                >
                  <span
                    v-if="item.accentColor"
                    class="h-1.5 w-1.5 shrink-0 rounded-full"
                    :style="{ backgroundColor: item.accentColor }"
                  />
                  <span class="truncate">{{ item.sourceLabel }}</span>
                </span>

                <span
                  v-if="form.coverUrl.trim() === item.value"
                  class="absolute top-1 right-1 flex h-4 w-4 items-center justify-center rounded-full bg-[#DB2777] text-white shadow-xs dark:bg-[#EC4899] dark:text-black"
                >
                  <Check class="h-2.5 w-2.5" />
                </span>
              </button>
            </div>

            <input
              v-model="form.coverUrl"
              type="text"
              placeholder="输入封面图片 URL 或点击上方缩略图选择"
              class="h-9 w-full rounded-lg border border-slate-200 bg-slate-50 px-3 text-xs text-slate-900 transition-colors focus:border-[#DB2777] focus:outline-none dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-white dark:focus:border-[#EC4899]"
            />
          </div>
        </div>

        <PopConfirm
          title="确认保存手动修改的标签？"
          description="将保存你编辑的元数据；若该曲目已整理，状态将自动变为待整理以便重新归档。"
          confirm-text="保存标签"
          variant="primary"
          placement="top"
          block
          :disabled="Boolean(library.busyAction)"
          @confirm="handleSaveMeta"
        >
          <button
            type="button"
            :disabled="Boolean(library.busyAction)"
            class="mt-2 flex h-11 w-full cursor-pointer items-center justify-center gap-2 rounded-lg bg-[#DB2777] text-sm font-medium text-white shadow-xs transition-colors hover:bg-[#BE185D] disabled:cursor-not-allowed disabled:opacity-40 dark:bg-[#EC4899] dark:text-black dark:shadow-none dark:hover:bg-[#F472B6]"
          >
            <Save class="h-4 w-4" />
            保存手动修改的标签
          </button>
        </PopConfirm>
      </template>

      <!-- Tab 2: Candidates -->
      <template v-else-if="activeSubTab === 'candidates'">
        <div
          v-if="track.candidates.length === 0"
          class="py-10 text-center text-xs text-slate-500 dark:text-slate-400"
        >
          暂无多源候选结果，请点击下方「刮削」获取各平台匹配项。
        </div>
        <div v-else class="space-y-2.5">
          <div
            v-for="cand in track.candidates"
            :key="cand.id"
            class="flex items-start gap-3 rounded-xl border border-slate-200 bg-slate-50 p-3 transition-colors hover:border-slate-300 dark:border-white/[0.08] dark:bg-[#0F172A]/75 dark:hover:border-white/[0.16]"
          >
            <div
              class="flex h-11 w-11 shrink-0 items-center justify-center overflow-hidden rounded-lg border border-slate-200 bg-slate-100 dark:border-white/[0.08] dark:bg-[#192134]"
            >
              <img
                v-if="cand.coverUrl && !brokenCandidateCovers.has(cand.coverUrl)"
                :src="cand.coverUrl"
                :alt="cand.album || cand.title"
                loading="lazy"
                class="h-full w-full object-cover"
                @error="markCandidateCoverBroken(cand.coverUrl!)"
              />
              <Disc3 v-else class="h-5 w-5 text-slate-400 dark:text-slate-500" />
            </div>
            <div class="min-w-0 flex-1">
              <div class="flex items-center justify-between gap-2">
                <p class="truncate text-sm font-medium text-slate-900 dark:text-white">
                  {{ cand.title }}
                </p>
                <span
                  class="shrink-0 rounded-full bg-pink-100 px-2 py-0.5 text-[11px] font-semibold tabular-nums text-pink-700 dark:bg-[#EC4899]/15 dark:text-pink-300"
                >
                  {{ cand.score }}%
                </span>
              </div>
              <p class="truncate text-xs text-slate-600 dark:text-slate-300">
                {{ cand.artist }} · {{ cand.album || '未知专辑' }}
                <span v-if="cand.year"> ({{ cand.year }})</span>
              </p>
              <div class="mt-1.5 flex items-center justify-between gap-2">
                <div class="flex min-w-0 items-center gap-1.5">
                  <span
                    class="inline-flex shrink-0 items-center gap-1 rounded-md bg-slate-200/70 px-1.5 py-0.5 text-[11px] font-medium text-slate-700 dark:bg-white/[0.08] dark:text-slate-200"
                  >
                    <span
                      class="h-1.5 w-1.5 rounded-full"
                      :style="{
                        backgroundColor:
                          SCRAPER_SOURCE_MAP[cand.sourceId]?.accentColor || '#EC4899',
                      }"
                    />
                    {{ SCRAPER_SOURCE_MAP[cand.sourceId]?.name || cand.sourceId }}
                  </span>
                  <span class="truncate text-[11px] text-slate-500 dark:text-slate-400">
                    {{ cand.matchReason }}
                  </span>
                </div>
                <PopConfirm
                  title="确认采用此候选元数据？"
                  :description="`将使用「${cand.title} - ${cand.artist}」替换当前刮削标签与封面。`"
                  confirm-text="确认采用"
                  variant="primary"
                  placement="top-end"
                  :disabled="Boolean(library.busyAction)"
                  @confirm="library.applyCandidate(track.id, cand.id)"
                >
                  <button
                    type="button"
                    :disabled="Boolean(library.busyAction)"
                    class="inline-flex shrink-0 cursor-pointer items-center gap-1 rounded-md bg-slate-200/80 px-2 py-1 text-[11px] font-medium text-slate-800 transition-colors hover:bg-[#DB2777] hover:text-white dark:bg-white/[0.08] dark:text-white dark:hover:bg-[#EC4899] dark:hover:text-black"
                  >
                    <Check class="h-3 w-3" />
                    采用
                  </button>
                </PopConfirm>
              </div>
            </div>
          </div>
        </div>
      </template>

      <!-- Tab 3: Lyrics -->
      <template v-else>
        <pre
          v-if="lyrics"
          class="font-mono-code rounded-lg border border-slate-200 bg-slate-50 p-3 text-xs leading-relaxed whitespace-pre-wrap text-slate-700 dark:border-white/[0.08] dark:bg-[#0F172A] dark:text-slate-300"
        >{{ lyrics }}</pre>
        <div v-else class="py-10 text-center text-xs text-slate-500 dark:text-slate-400">
          当前曲目暂无歌词，刮削网易云等国内音源时会自动抓取。
        </div>
      </template>
        </div>
      </Transition>
    </div>

    <!-- Bottom Sticky Action Bar -->
    <div
      class="shrink-0 border-t border-slate-200 bg-slate-50 p-4 dark:border-white/[0.08] dark:bg-[#121A2C]"
    >
      <div class="flex items-center gap-2.5">
        <button
          type="button"
          :disabled="library.isTrackBusy(track.id)"
          class="flex h-10 flex-1 cursor-pointer items-center justify-center gap-2 rounded-lg bg-[#DB2777] text-sm font-medium text-white transition-colors hover:bg-[#BE185D] disabled:cursor-not-allowed disabled:opacity-40 dark:bg-[#EC4899] dark:text-black dark:hover:bg-[#F472B6]"
          @click="openActionModal('scrape')"
        >
          <Loader2
            v-if="library.isTrackScraping(track.id)"
            class="h-4 w-4 animate-spin"
          />
          <Sparkles v-else class="h-4 w-4" />
          {{ library.isTrackScraping(track.id) ? '正在刮削...' : '重新刮削' }}
        </button>
        <PopConfirm
          v-if="track.status === 'organized'"
          title="确认撤销整理？"
          description="将删除整理目录中生成的文件（移动模式将还原回源目录），并恢复为待整理状态。"
          confirm-text="确认撤销"
          variant="warning"
          placement="top-end"
          block
          class="flex-1"
          :disabled="
            library.isTrackBusy(track.id) || library.busyAction === `undo:${track.id}`
          "
          @confirm="library.undoOrganizeOne(track.id)"
        >
          <button
            type="button"
            title="撤销已整理的文件并回到待整理状态"
            :disabled="
              library.isTrackBusy(track.id) || library.busyAction === `undo:${track.id}`
            "
            class="flex h-10 w-full cursor-pointer items-center justify-center gap-2 rounded-lg border border-amber-300 bg-amber-50 text-sm font-medium text-amber-800 transition-colors hover:bg-amber-100 disabled:cursor-not-allowed disabled:opacity-40 dark:border-amber-500/35 dark:bg-amber-500/15 dark:text-amber-200 dark:hover:bg-amber-500/25"
          >
            <Loader2
              v-if="library.busyAction === `undo:${track.id}`"
              class="h-4 w-4 animate-spin"
            />
            <Undo2 v-else class="h-4 w-4" />
            {{ library.busyAction === `undo:${track.id}` ? '正在撤销...' : '撤销整理' }}
          </button>
        </PopConfirm>
        <button
          v-else
          type="button"
          :title="
            Boolean(track.originalMeta.cue) && !settingsStore.hasFfmpeg
              ? '未检测到 FFmpeg，单文件整轨 CUE 分轨整理功能不可用'
              : track.status === 'pending_scrape'
                ? '未刮削，请先刮削后再整理'
                : '确认并立即整理'
          "
          :disabled="
            library.isTrackBusy(track.id) ||
            track.status === 'pending_scrape' ||
            (Boolean(track.originalMeta.cue) && !settingsStore.hasFfmpeg)
          "
          class="flex h-10 flex-1 cursor-pointer items-center justify-center gap-2 rounded-lg bg-[#2563EB] text-sm font-medium text-white transition-colors hover:bg-[#1D4ED8] disabled:cursor-not-allowed disabled:opacity-40 dark:hover:bg-[#3B82F6]"
          @click="openActionModal('organize')"
        >
          <Loader2
            v-if="library.isTrackOrganizing(track.id)"
            class="h-4 w-4 animate-spin"
          />
          <FolderOutput v-else class="h-4 w-4" />
          {{ library.isTrackOrganizing(track.id) ? '正在整理...' : '立即整理' }}
        </button>
      </div>
    </div>

    <TrackActionModal
      :open="actionModalOpen"
      :mode="actionModalMode"
      :track="track"
      @close="actionModalOpen = false"
    />
  </aside>
</template>
