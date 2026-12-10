<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref, watch } from 'vue';
import {
  X,
  Sparkles,
  FolderOutput,
  Loader2,
  FileAudio,
} from 'lucide-vue-next';
import {
  renderPathTemplate,
  SCRAPER_SOURCE_MAP,
  type ScraperSourceId,
  type TrackRecord,
} from '@sonictag/shared';
import { useLibraryStore } from '../stores/library';
import { useSettingsStore } from '../stores/settings';
import CustomSelect from './ui/CustomSelect.vue';

const props = defineProps<{
  open: boolean;
  mode: 'scrape' | 'organize';
  track: TrackRecord;
}>();

const emit = defineEmits<{
  (e: 'close'): void;
}>();

const library = useLibraryStore();
const settingsStore = useSettingsStore();

const queryTitle = ref('');
const queryArtist = ref('');
const queryAlbum = ref('');
const initialQuery = ref({ title: '', artist: '', album: '' });
const preferredSource = ref<ScraperSourceId | ''>('');

const sourceOptions = computed(() => {
  const enabled = new Set(settingsStore.settings.enabledSources);
  const orderedEnabled = settingsStore.settings.sourcePriority.filter((id) =>
    enabled.has(id)
  );
  return [
    { label: '自动按优先级匹配', value: '' },
    ...orderedEnabled.map((id) => ({
      label: `优先：${SCRAPER_SOURCE_MAP[id]?.name || id}`,
      value: id,
    })),
  ];
});

watch(
  () => [props.open, props.track.id, props.mode],
  () => {
    if (!props.open) return;
    const m = props.track.scrapedMeta || props.track.originalMeta;
    queryTitle.value = m.title || '';
    queryArtist.value = m.artist || '';
    queryAlbum.value = m.album || '';
    initialQuery.value = {
      title: queryTitle.value.trim(),
      artist: queryArtist.value.trim(),
      album: queryAlbum.value.trim(),
    };
    if (
      preferredSource.value &&
      !settingsStore.settings.enabledSources.includes(preferredSource.value)
    ) {
      preferredSource.value = '';
    }
  },
  { immediate: true }
);

const previewTargetPath = computed(() => {
  const m = {
    ...props.track.originalMeta,
    ...(props.track.scrapedMeta || {}),
  };
  const rel = renderPathTemplate(
    settingsStore.settings.pathTemplate,
    m,
    props.track.ext
  ).relativePath;
  return `${settingsStore.settings.targetDir || '/Music'}/${rel}`;
});

const organizeModeLabel = computed(() => {
  if (props.track.originalMeta.cue) {
    return 'CUE 无损分轨切割（不改动原整轨文件）';
  }
  const map: Record<string, string> = {
    copy: '复制（Copy）',
    move: '移动（Move）',
    hardlink: '硬链接（Hardlink · PT 保种安全）',
  };
  return map[settingsStore.settings.organizeMode] || settingsStore.settings.organizeMode;
});

const writeModeLabel = computed(() => {
  const effectiveMode =
    settingsStore.settings.organizeMode === 'hardlink'
      ? 'sidecar'
      : settingsStore.settings.metadataWriteMode;
  return effectiveMode === 'sidecar'
    ? '外置文件（生成 .nfo / .lrc / cover.jpg，不改音频）'
    : '内嵌写入（直接写入音频文件内部，不生成外置文件）';
});

const isBusy = computed(
  () =>
    library.isTrackBusy(props.track.id) ||
    library.busyAction === `scrape:${props.track.id}` ||
    library.busyAction === `organize:${props.track.id}`
);

async function handleSubmitScrape() {
  if (isBusy.value) return;
  const nextTitle = queryTitle.value.trim();
  const nextArtist = queryArtist.value.trim();
  const nextAlbum = queryAlbum.value.trim();
  const hasEditedQuery =
    nextTitle !== initialQuery.value.title ||
    nextArtist !== initialQuery.value.artist ||
    nextAlbum !== initialQuery.value.album;

  await library.scrapeOne(props.track.id, {
    preferredSource: preferredSource.value || undefined,
    queryOverride: hasEditedQuery
      ? {
          title: nextTitle || undefined,
          artist: nextArtist || undefined,
          album: nextAlbum || undefined,
        }
      : undefined,
  });
  emit('close');
}

async function handleSubmitOrganize() {
  if (isBusy.value) return;
  await library.organizeOne(props.track.id);
  emit('close');
}

function handleKeydown(e: KeyboardEvent) {
  if (props.open && e.key === 'Escape' && !isBusy.value) {
    emit('close');
  }
}

onMounted(() => {
  window.addEventListener('keydown', handleKeydown);
});

onUnmounted(() => {
  window.removeEventListener('keydown', handleKeydown);
});
</script>

<template>
  <Teleport to="body">
    <Transition name="modal-spring">
      <div
        v-if="open"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/50 p-4 backdrop-blur-xs"
        @click.self="!isBusy && emit('close')"
      >
        <div
          role="dialog"
          aria-modal="true"
          class="modal-panel w-full max-w-md rounded-2xl border border-slate-200 bg-white shadow-2xl dark:border-white/[0.1] dark:bg-[#192134]"
        >
        <!-- Header -->
        <div
          class="flex items-center justify-between border-b border-slate-200 px-5 py-4 dark:border-white/[0.08]"
        >
          <div class="flex items-center gap-2.5">
            <div
              :class="[
                'flex h-8 w-8 items-center justify-center rounded-lg',
                mode === 'scrape'
                  ? 'bg-pink-50 text-[#DB2777] dark:bg-[#EC4899]/15 dark:text-[#EC4899]'
                  : 'bg-blue-50 text-[#2563EB] dark:bg-blue-500/15 dark:text-blue-400',
              ]"
            >
              <Sparkles v-if="mode === 'scrape'" class="h-4 w-4" />
              <FolderOutput v-else class="h-4 w-4" />
            </div>
            <div>
              <h3 class="text-sm font-semibold text-slate-900 dark:text-white">
                {{ mode === 'scrape' ? '自定义重新刮削' : '确认立即整理' }}
              </h3>
              <p class="mt-0.5 max-w-[260px] truncate text-[11px] text-slate-500 dark:text-slate-400">
                {{ track.fileName }}
              </p>
            </div>
          </div>

          <button
            type="button"
            :disabled="isBusy"
            aria-label="关闭窗口"
            class="flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-900 disabled:opacity-40 dark:text-slate-400 dark:hover:bg-white/[0.08] dark:hover:text-white"
            @click="emit('close')"
          >
            <X class="h-4 w-4" />
          </button>
        </div>

        <!-- Body: Re-Scrape Mode -->
        <div v-if="mode === 'scrape'" class="space-y-3.5 p-5">
          <p class="text-xs leading-relaxed text-slate-500 dark:text-slate-400">
            当原文件名写错或自动识别不准时，可在此输入正确的歌曲名和歌手名重新搜索刮削。
          </p>

          <div>
            <label
              for="modal-scrape-title"
              class="mb-1 block text-xs font-medium text-slate-700 dark:text-slate-300"
            >
              歌曲名称
            </label>
            <input
              id="modal-scrape-title"
              v-model="queryTitle"
              type="text"
              placeholder="输入正确的歌曲名..."
              class="h-9 w-full rounded-lg border border-slate-200 bg-slate-50 px-3 text-sm text-slate-900 placeholder:text-slate-400 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-white dark:placeholder:text-slate-500"
              @keydown.enter="handleSubmitScrape"
            />
          </div>

          <div class="grid grid-cols-2 gap-3">
            <div>
              <label
                for="modal-scrape-artist"
                class="mb-1 block text-xs font-medium text-slate-700 dark:text-slate-300"
              >
                歌手名称（可选）
              </label>
              <input
                id="modal-scrape-artist"
                v-model="queryArtist"
                type="text"
                placeholder="输入歌手名..."
                class="h-9 w-full rounded-lg border border-slate-200 bg-slate-50 px-3 text-sm text-slate-900 placeholder:text-slate-400 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-white dark:placeholder:text-slate-500"
                @keydown.enter="handleSubmitScrape"
              />
            </div>
            <div>
              <label
                for="modal-scrape-album"
                class="mb-1 block text-xs font-medium text-slate-700 dark:text-slate-300"
              >
                专辑名称（可选）
              </label>
              <input
                id="modal-scrape-album"
                v-model="queryAlbum"
                type="text"
                placeholder="留空不限制专辑"
                class="h-9 w-full rounded-lg border border-slate-200 bg-slate-50 px-3 text-sm text-slate-900 placeholder:text-slate-400 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-white dark:placeholder:text-slate-500"
                @keydown.enter="handleSubmitScrape"
              />
            </div>
          </div>

          <div>
            <label class="mb-1 block text-xs font-medium text-slate-700 dark:text-slate-300">
              刮削源策略
            </label>
            <CustomSelect
              :model-value="preferredSource"
              :options="sourceOptions"
              aria-label="指定优先刮削源"
              class="w-full"
              @update:model-value="(v) => (preferredSource = v as ScraperSourceId | '')"
            />
          </div>
        </div>

        <!-- Body: Organize Mode -->
        <div v-else class="space-y-3.5 p-5">
          <div
            class="space-y-2.5 rounded-xl border border-slate-200 bg-slate-50 p-3.5 text-xs dark:border-white/[0.08] dark:bg-[#0F172A]"
          >
            <div class="flex items-start gap-2">
              <FileAudio class="mt-0.5 h-4 w-4 shrink-0 text-slate-400" />
              <div class="min-w-0">
                <p class="text-[11px] text-slate-500 dark:text-slate-400">整理目标路径</p>
                <p class="font-mono-code mt-0.5 break-all font-medium text-blue-700 dark:text-blue-300">
                  {{ previewTargetPath }}
                </p>
              </div>
            </div>
            <div class="border-t border-slate-200 pt-2.5 dark:border-white/[0.08]">
              <p class="text-[11px] text-slate-500 dark:text-slate-400">整理方式</p>
              <p class="mt-0.5 font-medium text-slate-800 dark:text-slate-200">
                {{ organizeModeLabel }}
              </p>
            </div>
            <div class="border-t border-slate-200 pt-2.5 dark:border-white/[0.08]">
              <p class="text-[11px] text-slate-500 dark:text-slate-400">元数据写入</p>
              <p class="mt-0.5 font-medium text-slate-800 dark:text-slate-200">
                {{ writeModeLabel }}
              </p>
            </div>
          </div>
        </div>

        <!-- Footer -->
        <div
          class="flex items-center justify-end gap-2.5 border-t border-slate-200 px-5 py-3.5 dark:border-white/[0.08]"
        >
          <button
            type="button"
            :disabled="isBusy"
            class="inline-flex h-9 cursor-pointer items-center justify-center rounded-lg border border-slate-200 bg-white px-4 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 disabled:opacity-40 dark:border-white/[0.1] dark:bg-white/[0.04] dark:text-slate-200 dark:hover:bg-white/[0.08]"
            @click="emit('close')"
          >
            取消
          </button>

          <button
            v-if="mode === 'scrape'"
            type="button"
            :disabled="isBusy"
            class="inline-flex h-9 cursor-pointer items-center justify-center gap-1.5 rounded-lg bg-[#DB2777] px-4 text-xs font-medium text-white transition-colors hover:bg-[#BE185D] disabled:cursor-not-allowed disabled:opacity-40 dark:bg-[#EC4899] dark:text-black dark:hover:bg-[#F472B6]"
            @click="handleSubmitScrape"
          >
            <Loader2 v-if="isBusy" class="h-3.5 w-3.5 animate-spin" />
            <Sparkles v-else class="h-3.5 w-3.5" />
            {{ isBusy ? '正在刮削...' : '开始刮削' }}
          </button>

          <button
            v-else
            type="button"
            :disabled="isBusy"
            class="inline-flex h-9 cursor-pointer items-center justify-center gap-1.5 rounded-lg bg-[#2563EB] px-4 text-xs font-medium text-white transition-colors hover:bg-[#1D4ED8] disabled:cursor-not-allowed disabled:opacity-40 dark:hover:bg-[#3B82F6]"
            @click="handleSubmitOrganize"
          >
            <Loader2 v-if="isBusy" class="h-3.5 w-3.5 animate-spin" />
            <FolderOutput v-else class="h-3.5 w-3.5" />
            {{ isBusy ? '正在整理...' : '立即整理' }}
          </button>
        </div>
      </div>
      </div>
    </Transition>
  </Teleport>
</template>
