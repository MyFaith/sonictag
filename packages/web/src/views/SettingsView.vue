<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue';
import {
  FolderOpen,
  FolderSync,
  FileText,
  Save,
  ArrowUp,
  ArrowDown,
  Copy,
  MoveRight,
  Link2,
  Sparkles,
  Check,
  Loader2,
  FileCode2,
  FileAudio,
  CheckCircle2,
  MinusCircle,
  Lock,
  Bot,
  Radar,
  FolderOutput,
  Play,
  RefreshCw,
  ChevronRight,
  Info,
  Disc3,
  ShieldCheck,
  Layers,
  Cpu,
  AlertTriangle,
  XCircle,
  Terminal,
} from 'lucide-vue-next';
import type { SettingsSection } from '../components/SidebarNav.vue';
import {
  renderPathTemplate,
  SCRAPER_SOURCE_MAP,
  TEMPLATE_PRESETS,
  TEMPLATE_VARIABLES,
  type AppSettings,
  type MetadataWriteMode,
  type OrganizeMode,
  type ScrapeFieldsConfig,
  type ScraperSourceId,
} from '@sonictag/shared';
import { useSettingsStore } from '../stores/settings';
import { useLibraryStore } from '../stores/library';
import DirectoryPickerModal from '../components/DirectoryPickerModal.vue';
import CustomCheckbox from '../components/ui/CustomCheckbox.vue';
import PopConfirm from '../components/ui/PopConfirm.vue';

const props = defineProps<{
  activeSection: SettingsSection;
}>();

const settingsStore = useSettingsStore();
const library = useLibraryStore();

const form = reactive<AppSettings>({
  ...settingsStore.settings,
  scrapeFields: { ...settingsStore.settings.scrapeFields },
  automation: {
    ...settingsStore.settings.automation,
    autoScan: { ...settingsStore.settings.automation.autoScan },
    autoScrape: { ...settingsStore.settings.automation.autoScrape },
    autoOrganize: { ...settingsStore.settings.automation.autoOrganize },
  },
});

watch(
  () => settingsStore.settings,
  (val) => {
    Object.assign(form, {
      ...val,
      scrapeFields: { ...val.scrapeFields },
      sourcePriority: [...val.sourcePriority],
      enabledSources: [...val.enabledSources],
      automation: {
        ...val.automation,
        autoScan: { ...val.automation.autoScan },
        autoScrape: { ...val.automation.autoScrape },
        autoOrganize: { ...val.automation.autoOrganize },
      },
    });
  },
  { immediate: true, deep: true }
);

const pickerOpen = ref(false);
const pickerField = ref<'sourceDir' | 'targetDir'>('sourceDir');
const pathTemplateInputRef = ref<HTMLInputElement | null>(null);

const settingSectionMeta: Record<
  SettingsSection,
  { label: string; desc: string; icon: typeof FolderOpen }
> = {
  directories: {
    label: '目录配置',
    desc: '配置源目录与整理目录，支持浏览本机目录结构',
    icon: FolderOpen,
  },
  organize: {
    label: '整理与写入',
    desc: '配置文件整理模式（复制/移动/硬链接）与元数据写入策略',
    icon: FolderSync,
  },
  naming: {
    label: '命名格式',
    desc: '自定义整理后的文件夹层级与音频文件命名模板',
    icon: FileText,
  },
  scrapers: {
    label: '刮削配置',
    desc: '勾选需要刮削的字段、繁简转换以及多平台数据源优先级',
    icon: Sparkles,
  },
  automation: {
    label: '自动化',
    desc: '自动检测新曲入库，按规则串联自动刮削与自动整理流水线',
    icon: Bot,
  },
  about: {
    label: '关于',
    desc: '了解 SonicTag 项目介绍、核心特性与当前版本信息',
    icon: Info,
  },
};

const currentSectionMeta = computed(() => settingSectionMeta[props.activeSection]);

const scrapeFieldOptions: Array<{
  key: keyof ScrapeFieldsConfig;
  label: string;
}> = [
  { key: 'title', label: '歌曲标题' },
  { key: 'artist', label: '艺术家' },
  { key: 'albumArtist', label: '专辑艺术家' },
  { key: 'album', label: '专辑名' },
  { key: 'year', label: '发行年份' },
  { key: 'trackNumber', label: '音轨号' },
  { key: 'discNumber', label: '碟片号' },
  { key: 'genre', label: '流派' },
  { key: 'cover', label: '专辑封面' },
  { key: 'lyrics', label: '歌词' },
];

const allScrapeFieldsSelected = computed(() =>
  scrapeFieldOptions.every((opt) => form.scrapeFields[opt.key])
);

function toggleAllScrapeFields() {
  const next = !allScrapeFieldsSelected.value;
  for (const opt of scrapeFieldOptions) {
    form.scrapeFields[opt.key] = next;
  }
}

const envSummary = computed(() => {
  const checks = settingsStore.environmentInfo?.checks || [];
  if (!checks.length) return null;
  const missingCount = checks.filter((c) => c.status === 'missing').length;
  const warnCount = checks.filter((c) => c.status === 'warn').length;
  if (missingCount > 0) {
    return {
      tone: 'danger' as const,
      label: `${missingCount} 项必需依赖异常`,
    };
  }
  if (warnCount > 0) {
    return {
      tone: 'warn' as const,
      label: `${warnCount} 项可选依赖未就绪`,
    };
  }
  return {
    tone: 'ok' as const,
    label: `全部 ${checks.length} 项环境依赖已就绪`,
  };
});

watch(
  () => props.activeSection,
  (sec) => {
    if (sec === 'automation') {
      settingsStore.fetchAutomationStatus();
    } else if (sec === 'about' && !settingsStore.environmentInfo) {
      settingsStore.fetchEnvironment();
    }
  }
);

onMounted(() => {
  settingsStore.fetchAutomationStatus();
  if (props.activeSection === 'about') {
    settingsStore.fetchEnvironment();
  }
});

function openPicker(field: 'sourceDir' | 'targetDir') {
  pickerField.value = field;
  pickerOpen.value = true;
}

function handleDirSelected(dir: string) {
  form[pickerField.value] = dir;
  pickerOpen.value = false;
}

const samplePreview = computed(() => {
  return renderPathTemplate(
    form.pathTemplate,
    {
      title: '爱在西元前',
      artist: '周杰伦',
      albumArtist: '周杰伦',
      album: '范特西',
      year: 2001,
      trackNumber: 1,
      totalTracks: 10,
      discNumber: 1,
      genre: 'Pop',
    },
    '.flac'
  ).relativePath;
});

function insertVariable(token: string) {
  const input = pathTemplateInputRef.value;
  if (input && typeof input.selectionStart === 'number') {
    const start = input.selectionStart;
    const end = input.selectionEnd ?? start;
    form.pathTemplate =
      form.pathTemplate.slice(0, start) + token + form.pathTemplate.slice(end);
    requestAnimationFrame(() => {
      input.focus();
      const pos = start + token.length;
      input.setSelectionRange(pos, pos);
    });
  } else {
    form.pathTemplate = `${form.pathTemplate}${token}`;
  }
}

function applyPreset(pathTemplate: string) {
  form.pathTemplate = pathTemplate;
}

function toggleSource(id: ScraperSourceId) {
  const idx = form.enabledSources.indexOf(id);
  if (idx >= 0) {
    if (form.enabledSources.length <= 1) {
      library.pushToast('info', '至少需要保留一个启用的刮削源');
      return;
    }
    form.enabledSources.splice(idx, 1);
  } else {
    form.enabledSources.push(id);
  }
}

function moveSource(index: number, delta: -1 | 1) {
  const target = index + delta;
  if (target < 0 || target >= form.sourcePriority.length) return;
  const copy = [...form.sourcePriority];
  const [item] = copy.splice(index, 1);
  copy.splice(target, 0, item);
  form.sourcePriority = copy;
}

async function handleSave() {
  try {
    await settingsStore.save({
      ...form,
      scrapeFields: { ...form.scrapeFields },
      automation: {
        ...form.automation,
        autoScan: { ...form.automation.autoScan },
        autoScrape: { ...form.automation.autoScrape },
        autoOrganize: { ...form.automation.autoOrganize },
      },
    });
    library.pushToast('success', '系统设置已保存');
  } catch (err) {
    library.pushToast('error', err instanceof Error ? err.message : '保存设置失败');
  }
}

async function handleRunAutomationNow() {
  try {
    await settingsStore.save({
      ...form,
      scrapeFields: { ...form.scrapeFields },
      automation: {
        ...form.automation,
        autoScan: { ...form.automation.autoScan },
        autoScrape: { ...form.automation.autoScrape },
        autoOrganize: { ...form.automation.autoOrganize },
      },
    });
    const res = await settingsStore.runAutomationNow();
    await library.fetchTracks();
    await library.fetchTasks();
    library.pushToast('success', res.status.lastResult || '自动化流程已执行完成');
  } catch (err) {
    library.pushToast('error', err instanceof Error ? err.message : '执行自动化失败');
  }
}

const autoScanModes: Array<{
  id: 'both' | 'watch' | 'poll';
  title: string;
  desc: string;
}> = [
  {
    id: 'both',
    title: '实时监听 + 定时兜底',
    desc: '推荐：目录有新文件即触发，同时按周期兜底防漏检',
  },
  {
    id: 'watch',
    title: '仅实时监听',
    desc: '通过文件系统事件实时监测源目录变更，零空转',
  },
  {
    id: 'poll',
    title: '仅定时轮询',
    desc: '按固定分钟间隔扫描源目录，兼容 NAS / SMB 挂载盘',
  },
];

function formatAutomationTime(iso: string | null): string {
  if (!iso) return '—';
  return new Date(iso).toLocaleString('zh-CN', { hour12: false });
}

const organizeModes: Array<{
  id: OrganizeMode;
  title: string;
  subtitle: string;
  icon: typeof Copy;
  tag: string;
}> = [
  {
    id: 'copy',
    title: '复制（Copy）',
    subtitle: '保留源文件做种，复制后可安全内嵌写入标签与封面（支持 APFS/Btrfs 零空间 CoW）',
    icon: Copy,
    tag: '推荐 · PT友好',
  },
  {
    id: 'move',
    title: '移动（Move）',
    subtitle: '将源文件直接移动并重命名到整理目录，适合无需保留原文件的曲库',
    icon: MoveRight,
    tag: '非做种曲库',
  },
  {
    id: 'hardlink',
    title: '硬链接（Hardlink）',
    subtitle: '零额外磁盘空间，与源文件共享同一 inode 数据块（需同分区）',
    icon: Link2,
    tag: '零空间 · 同分区',
  },
];

const metadataWriteModes: Array<{
  id: MetadataWriteMode;
  title: string;
  subtitle: string;
  badge: string;
  icon: typeof FileCode2;
  pros: string[];
  cons: string[];
}> = [
  {
    id: 'sidecar',
    title: '外置文件刮削（Sidecar）',
    subtitle: '不修改音频文件任何字节，在整理目录生成 .nfo 元数据、.lrc 歌词与 cover.jpg 封面',
    badge: 'PT 做种 100% 安全',
    icon: FileCode2,
    pros: [
      '与硬链接模式完美兼容，绝不破坏 PT 客户端 Hash 校验与做种',
      '原音频零改动、零重封装风险，完整保留母带/无损文件原始指纹',
      '整理速度极快，几乎无额外磁盘写入与 CPU 编解码开销',
    ],
    cons: [
      '依赖音乐服务器或播放器支持外挂文件（如 Navidrome / Jellyfin / Emby / Plex / Kodi）',
      '单独拷贝音频文件到手机、车载或本地播放器时，可能无法直接显示刮削后的封面与标签',
    ],
  },
  {
    id: 'embedded',
    title: '写入音乐文件内部（Embedded）',
    subtitle: '将刮削到的标题、歌手、专辑、封面与歌词直接内嵌写入目标音频文件标签区',
    badge: '通用性最强',
    icon: FileAudio,
    pros: [
      '所有本地播放器、手机、车载、Apple Music/iTunes 均可直接读取完整标签与内嵌封面',
      '单文件自包含元数据，任意拷贝、分享或迁移目录都不会丢失信息',
      '整理目录干净整洁，不生成额外的 .nfo / .lrc / cover.jpg 外置文件',
    ],
    cons: [
      '与硬链接 + PT 做种冲突：修改音频字节会导致源文件 Hash 变化、破坏 PT 做种',
      '如需兼顾 PT 保种与内嵌标签，必须搭配「复制（CoW Reflink）」模式使用',
      'FLAC / M4A 等格式内嵌写入会带来少量磁盘 I/O 开销（需系统具备 ffmpeg）',
    ],
  },
];

function selectOrganizeMode(mode: OrganizeMode) {
  form.organizeMode = mode;
  if (mode === 'hardlink') {
    form.metadataWriteMode = 'sidecar';
    form.embedTagsOnCopyMove = false;
  }
}

function selectMetadataWriteMode(mode: MetadataWriteMode) {
  if (mode === 'embedded' && form.organizeMode === 'hardlink') {
    return;
  }
  form.metadataWriteMode = mode;
  form.embedTagsOnCopyMove = mode === 'embedded';
}
</script>

<template>
  <div class="mx-auto flex h-full min-h-0 w-full max-w-5xl flex-col gap-5">
    <!-- Header with Breadcrumb -->
    <div class="flex shrink-0 flex-wrap items-center justify-between gap-3">
      <div>
        <div class="flex items-center gap-1.5 text-xs font-medium text-slate-500 dark:text-slate-400">
          <span>系统设置</span>
          <ChevronRight class="h-3.5 w-3.5 text-slate-400 dark:text-slate-500" aria-hidden="true" />
          <span class="text-[#DB2777] dark:text-[#EC4899]">{{ currentSectionMeta.label }}</span>
        </div>
        <h2 class="mt-1 text-xl font-semibold tracking-tight text-slate-900 dark:text-white">
          {{ currentSectionMeta.label }}
        </h2>
        <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
          {{ currentSectionMeta.desc }}
        </p>
      </div>
      <PopConfirm
        v-if="activeSection !== 'about'"
        title="确认保存系统设置？"
        description="新的目录路径、整理与写入策略、命名模板及刮削源配置将立即生效。"
        confirm-text="保存设置"
        variant="primary"
        placement="bottom-end"
        :disabled="settingsStore.saving"
        @confirm="handleSave"
      >
        <button
          type="button"
          :disabled="settingsStore.saving"
          class="inline-flex h-10 cursor-pointer items-center gap-2 rounded-lg bg-[#DB2777] px-5 text-sm font-medium text-white transition-colors hover:bg-[#BE185D] disabled:opacity-50 dark:bg-[#EC4899] dark:text-black dark:hover:bg-[#F472B6]"
        >
          <Loader2 v-if="settingsStore.saving" class="h-4 w-4 animate-spin" />
          <Save v-else class="h-4 w-4" />
          保存设置
        </button>
      </PopConfirm>
    </div>

    <!-- Active Section Content (Local Scroll + Non-linear Section Transition) -->
    <div class="min-h-0 min-w-0 flex-1 overflow-y-auto pr-1 pb-6">
      <Transition name="page-switch" mode="out-in">
        <div :key="activeSection" class="space-y-6">
    <!-- Section 1: Directories -->
    <section
      v-if="activeSection === 'directories'"
      class="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
    >
      <h3 class="text-base font-semibold text-slate-900 dark:text-white">目录配置</h3>
      <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">
        源目录用于增量扫描待处理音频；整理目录为最终按规范结构生成的音乐库路径
      </p>

      <div class="mt-4 grid gap-4">
        <div>
          <label
            for="sourceDir"
            class="mb-1.5 block text-xs font-medium text-slate-700 dark:text-slate-300"
          >
            源目录（Source Directory）
          </label>
          <div class="flex gap-2">
            <input
              id="sourceDir"
              v-model="form.sourceDir"
              type="text"
              placeholder="/path/to/downloads/music"
              class="font-mono-code h-10 flex-1 rounded-lg border border-slate-200 bg-slate-50 px-3 text-sm text-slate-900 placeholder:text-slate-400 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-white dark:placeholder:text-slate-500"
            />
            <button
              type="button"
              class="inline-flex h-10 cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-3.5 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 dark:border-white/[0.12] dark:bg-white/[0.05] dark:text-slate-200 dark:hover:bg-white/[0.1]"
              @click="openPicker('sourceDir')"
            >
              <FolderOpen class="h-4 w-4 text-[#DB2777] dark:text-[#EC4899]" />
              浏览
            </button>
          </div>
        </div>

        <div>
          <label
            for="targetDir"
            class="mb-1.5 block text-xs font-medium text-slate-700 dark:text-slate-300"
          >
            整理目录（Target Library Directory）
          </label>
          <div class="flex gap-2">
            <input
              id="targetDir"
              v-model="form.targetDir"
              type="text"
              placeholder="/path/to/music-library"
              class="font-mono-code h-10 flex-1 rounded-lg border border-slate-200 bg-slate-50 px-3 text-sm text-slate-900 placeholder:text-slate-400 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-white dark:placeholder:text-slate-500"
            />
            <button
              type="button"
              class="inline-flex h-10 cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-3.5 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 dark:border-white/[0.12] dark:bg-white/[0.05] dark:text-slate-200 dark:hover:bg-white/[0.1]"
              @click="openPicker('targetDir')"
            >
              <FolderOpen class="h-4 w-4 text-[#2563EB] dark:text-[#3B82F6]" />
              浏览
            </button>
          </div>
        </div>
      </div>
    </section>

    <!-- Section 2: Organize Mode & Metadata Write Strategy -->
    <section
      v-else-if="activeSection === 'organize'"
      class="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
    >
      <h3 class="text-base font-semibold text-slate-900 dark:text-white">
        整理方式与元数据写入策略
      </h3>
      <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">
        分别配置文件整理方式与刮削元数据的保存位置，按你的 PT 保种与播放场景灵活组合
      </p>

      <!-- 2A: File Organize Mode -->
      <div class="mt-4">
        <p class="mb-2.5 text-xs font-medium text-slate-700 dark:text-slate-300">文件整理方式</p>
        <div class="grid gap-3 md:grid-cols-3">
          <button
            v-for="mode in organizeModes"
            :key="mode.id"
            type="button"
            :class="[
              'flex cursor-pointer flex-col justify-between rounded-xl border p-4 text-left transition-all duration-150',
              form.organizeMode === mode.id
                ? 'border-[#DB2777] bg-pink-50/70 ring-1 ring-inset ring-[#DB2777]/35 dark:border-[#EC4899] dark:bg-[#EC4899]/10 dark:ring-[#EC4899]/40'
                : 'border-slate-200 bg-slate-50/80 hover:border-slate-300 dark:border-white/[0.08] dark:bg-[#0F172A]/70 dark:hover:border-white/[0.18]',
            ]"
            @click="selectOrganizeMode(mode.id)"
          >
            <div>
              <div class="flex items-center justify-between gap-2">
                <component :is="mode.icon" class="h-4.5 w-4.5 text-[#DB2777] dark:text-[#EC4899]" />
                <span
                  class="rounded-full bg-slate-200/80 px-2 py-0.5 text-[10px] text-slate-700 dark:bg-white/[0.08] dark:text-slate-300"
                >
                  {{ mode.tag }}
                </span>
              </div>
              <p class="mt-3 text-sm font-semibold text-slate-900 dark:text-white">
                {{ mode.title }}
              </p>
              <p class="mt-1 text-xs leading-relaxed text-slate-600 dark:text-slate-400">
                {{ mode.subtitle }}
              </p>
            </div>
          </button>
        </div>
      </div>

      <!-- 2B: Metadata Write Mode (Sidecar vs Embedded) with Pros & Cons -->
      <div class="mt-6">
        <p class="mb-2.5 text-xs font-medium text-slate-700 dark:text-slate-300">
          刮削元数据写入方式（外置文件 vs 写入音频内部）
        </p>
        <div class="grid gap-4 md:grid-cols-2">
          <button
            v-for="item in metadataWriteModes"
            :key="item.id"
            type="button"
            :disabled="item.id === 'embedded' && form.organizeMode === 'hardlink'"
            :class="[
              'flex flex-col rounded-xl border p-4 text-left transition-all duration-150',
              item.id === 'embedded' && form.organizeMode === 'hardlink'
                ? 'cursor-not-allowed border-slate-200 bg-slate-100/80 opacity-55 dark:border-white/[0.06] dark:bg-[#0F172A]/40'
                : form.metadataWriteMode === item.id
                  ? 'cursor-pointer border-[#DB2777] bg-pink-50/70 ring-1 ring-inset ring-[#DB2777]/35 dark:border-[#EC4899] dark:bg-[#EC4899]/10 dark:ring-[#EC4899]/40'
                  : 'cursor-pointer border-slate-200 bg-slate-50/80 hover:border-slate-300 dark:border-white/[0.08] dark:bg-[#0F172A]/70 dark:hover:border-white/[0.18]',
            ]"
            @click="selectMetadataWriteMode(item.id)"
          >
            <div class="flex items-center justify-between gap-2">
              <div class="flex items-center gap-2">
                <component :is="item.icon" class="h-4.5 w-4.5 text-[#DB2777] dark:text-[#EC4899]" />
                <span class="text-sm font-semibold text-slate-900 dark:text-white">
                  {{ item.title }}
                </span>
              </div>
              <span
                v-if="item.id === 'embedded' && form.organizeMode === 'hardlink'"
                class="inline-flex items-center gap-1 rounded-full bg-slate-200 px-2 py-0.5 text-[10px] font-medium text-slate-600 dark:bg-white/[0.1] dark:text-slate-300"
              >
                <Lock class="h-3 w-3" />
                硬链接不可用
              </span>
              <span
                v-else
                :class="[
                  'rounded-full px-2 py-0.5 text-[10px] font-medium',
                  item.id === 'sidecar'
                    ? 'bg-emerald-100 text-emerald-800 dark:bg-emerald-500/15 dark:text-emerald-300'
                    : 'bg-blue-100 text-blue-800 dark:bg-blue-500/20 dark:text-blue-300',
                ]"
              >
                {{ item.badge }}
              </span>
            </div>
            <p class="mt-1.5 text-xs leading-relaxed text-slate-600 dark:text-slate-400">
              {{ item.subtitle }}
            </p>

            <!-- Pros -->
            <div class="mt-3.5 space-y-1.5 border-t border-slate-200 pt-3 dark:border-white/[0.07]">
              <p class="text-[11px] font-semibold tracking-wide text-emerald-700 dark:text-emerald-400">
                优点
              </p>
              <ul class="space-y-1">
                <li
                  v-for="(pro, idx) in item.pros"
                  :key="idx"
                  class="flex items-start gap-1.5 text-xs leading-relaxed text-slate-700 dark:text-slate-200"
                >
                  <CheckCircle2
                    class="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-600 dark:text-emerald-400"
                  />
                  <span>{{ pro }}</span>
                </li>
              </ul>
            </div>

            <!-- Cons -->
            <div class="mt-3 space-y-1.5 border-t border-slate-200 pt-3 dark:border-white/[0.07]">
              <p class="text-[11px] font-semibold tracking-wide text-amber-700 dark:text-amber-400">
                缺点 / 注意
              </p>
              <ul class="space-y-1">
                <li
                  v-for="(con, idx) in item.cons"
                  :key="idx"
                  class="flex items-start gap-1.5 text-xs leading-relaxed text-slate-600 dark:text-slate-400"
                >
                  <MinusCircle
                    class="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-600 dark:text-amber-400"
                  />
                  <span>{{ con }}</span>
                </li>
              </ul>
            </div>
          </button>
        </div>
      </div>

      <!-- Copy CoW Reflink option (only relevant for Copy mode) -->
      <div
        v-if="form.organizeMode === 'copy'"
        class="mt-4 rounded-xl border border-slate-200 bg-slate-50 p-4 dark:border-white/[0.08] dark:bg-[#0F172A]/60"
      >
        <div
          class="flex cursor-pointer items-center justify-between gap-3"
          @click="form.copyUseReflink = !form.copyUseReflink"
        >
          <span class="text-xs text-slate-700 dark:text-slate-200">
            优先尝试 Copy-on-Write 克隆（APFS / Btrfs / XFS 零额外空间，写入标签时自动写时复制不影响 PT 做种）
          </span>
          <CustomCheckbox
            v-model="form.copyUseReflink"
            aria-label="优先尝试 Copy-on-Write 克隆"
            @click.stop
          />
        </div>
      </div>
    </section>

    <!-- Section 3: Naming Template -->
    <section
      v-else-if="activeSection === 'naming'"
      class="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
    >
      <h3 class="text-base font-semibold text-slate-900 dark:text-white">
        整理目录与文件名格式
      </h3>
      <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">
        选择预设方案或点击下方变量芯片，自定义整理后的文件夹层级与文件名
      </p>

      <!-- Presets -->
      <div class="mt-4 grid gap-2 sm:grid-cols-2">
        <button
          v-for="preset in TEMPLATE_PRESETS"
          :key="preset.id"
          type="button"
          :class="[
            'cursor-pointer rounded-xl border p-3 text-left transition-colors',
            form.pathTemplate === preset.pathTemplate
              ? 'border-[#DB2777] bg-pink-50/50 dark:border-[#EC4899] dark:bg-[#EC4899]/10'
              : 'border-slate-200 bg-slate-50/80 hover:border-[#DB2777]/60 dark:border-white/[0.08] dark:bg-[#0F172A]/70 dark:hover:border-[#EC4899]/50',
          ]"
          @click="applyPreset(preset.pathTemplate)"
        >
          <p class="text-xs font-semibold text-slate-900 dark:text-white">{{ preset.name }}</p>
          <p class="font-mono-code mt-1 truncate text-[11px] text-[#BE185D] dark:text-pink-300">
            {{ preset.pathTemplate }}
          </p>
          <p class="mt-1 text-[11px] text-slate-500 dark:text-slate-400">
            {{ preset.description }}
          </p>
        </button>
      </div>

      <!-- Unified Path Template Input -->
      <div class="mt-4">
        <label
          for="pathTemplate"
          class="mb-1.5 block text-xs font-medium text-slate-700 dark:text-slate-300"
        >
          整理路径模板（用 <code class="font-mono-code">/</code> 分隔目录，最后一段为文件名，自动保留原扩展名）
        </label>
        <input
          id="pathTemplate"
          ref="pathTemplateInputRef"
          v-model="form.pathTemplate"
          type="text"
          placeholder="{albumArtist}/{album} ({year})/{track2} - {title}"
          class="font-mono-code h-10 w-full rounded-lg border border-slate-200 bg-slate-50 px-3 text-sm text-slate-900 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-white"
        />
      </div>

      <!-- Preset Variable Chips -->
      <div class="mt-3">
        <p class="mb-2 text-[11px] text-slate-500 dark:text-slate-400">
          点击变量或分隔符插入到模板光标位置：
        </p>
        <div class="flex flex-wrap gap-1.5">
          <button
            v-for="v in TEMPLATE_VARIABLES"
            :key="v.token"
            type="button"
            :title="`${v.description} (示例: ${v.example})`"
            class="font-mono-code cursor-pointer rounded-md border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs text-slate-800 transition-colors hover:border-[#DB2777]/60 hover:text-[#BE185D] dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-slate-200 dark:hover:border-[#EC4899]/60 dark:hover:text-pink-300"
            @click="insertVariable(v.token)"
          >
            {{ v.token }}
            <span class="ml-1 font-sans text-[10px] text-slate-500 dark:text-slate-400">
              {{ v.label }}
            </span>
          </button>
          <button
            type="button"
            title="插入目录层级分隔符 /"
            class="font-mono-code cursor-pointer rounded-md border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs text-slate-800 transition-colors hover:border-[#DB2777]/60 hover:text-[#BE185D] dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-slate-200 dark:hover:border-[#EC4899]/60 dark:hover:text-pink-300"
            @click="insertVariable('/')"
          >
            /
            <span class="ml-1 font-sans text-[10px] text-slate-500 dark:text-slate-400">
              目录分隔
            </span>
          </button>
        </div>
      </div>

      <!-- Live Preview -->
      <div
        class="mt-4 rounded-xl border border-blue-200 bg-blue-50/70 p-3.5 dark:border-blue-500/25 dark:bg-[#0F172A]"
      >
        <p class="text-[11px] font-medium text-slate-500 dark:text-slate-400">实时整理路径预览</p>
        <p class="font-mono-code mt-1 break-all text-sm text-blue-700 dark:text-blue-300">
          {{ (form.targetDir || '/Music') + '/' + samplePreview }}
        </p>
      </div>
    </section>

    <!-- Section 4: Scrape Fields & Scraper Sources Priority -->
    <div v-else-if="activeSection === 'scrapers'" class="space-y-5">
      <!-- 4A: Scrape Fields (Compact Inline Chips) -->
      <section
        class="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
      >
        <div class="flex flex-wrap items-center justify-between gap-2">
          <div>
            <h3 class="text-base font-semibold text-slate-900 dark:text-white">刮削内容项</h3>
            <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
              勾选需要刮削与写入的字段，整理时自动按「外置文件」或「写入音频内部」策略生效
            </p>
          </div>
          <button
            type="button"
            class="cursor-pointer rounded-lg border border-slate-200 bg-slate-50 px-2.5 py-1 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-slate-200 dark:hover:bg-white/[0.08]"
            @click="toggleAllScrapeFields"
          >
            {{ allScrapeFieldsSelected ? '取消全选' : '全选' }}
          </button>
        </div>

        <div class="mt-3.5 flex flex-wrap gap-2">
          <div
            v-for="field in scrapeFieldOptions"
            :key="field.key"
            role="checkbox"
            :aria-checked="form.scrapeFields[field.key]"
            :class="[
              'inline-flex cursor-pointer items-center gap-2 rounded-lg border px-3 py-1.5 text-xs font-medium transition-all duration-150 select-none',
              form.scrapeFields[field.key]
                ? 'border-[#DB2777]/50 bg-pink-50 text-[#BE185D] dark:border-[#EC4899]/50 dark:bg-[#EC4899]/15 dark:text-pink-200'
                : 'border-slate-200 bg-slate-50 text-slate-600 hover:border-slate-300 dark:border-white/[0.08] dark:bg-[#0F172A]/70 dark:text-slate-400 dark:hover:border-white/[0.18]',
            ]"
            @click="form.scrapeFields[field.key] = !form.scrapeFields[field.key]"
          >
            <CustomCheckbox
              v-model="form.scrapeFields[field.key]"
              :aria-label="field.label"
              @click.stop
            />
            <span>{{ field.label }}</span>
          </div>
        </div>

        <!-- Traditional to Simplified Chinese Toggle -->
        <div
          class="mt-4 flex cursor-pointer items-center justify-between gap-3 rounded-xl border border-slate-200 bg-slate-50 px-3.5 py-2.5 dark:border-white/[0.08] dark:bg-[#0F172A]/60"
          @click="
            form.convertTraditionalToSimplified = !form.convertTraditionalToSimplified
          "
        >
          <div>
            <p class="text-xs font-medium text-slate-900 dark:text-white">
              刮削结果繁体自动转简体（OpenCC）
            </p>
            <p class="mt-0.5 text-[11px] text-slate-500 dark:text-slate-400">
              开启后，自动将刮削到的标题、歌手、专辑、流派及歌词中的繁体中文统一转为简体中文（如「葉惠美」→「叶惠美」）
            </p>
          </div>
          <CustomCheckbox
            v-model="form.convertTraditionalToSimplified"
            aria-label="刮削结果繁体自动转简体"
            @click.stop
          />
        </div>
      </section>

      <!-- 4B: Scraper Sources Priority & Same-Album Affinity -->
      <section
        class="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
      >
        <div class="flex flex-wrap items-start justify-between gap-3">
          <div>
            <h3 class="text-base font-semibold text-slate-900 dark:text-white">
              刮削源优先级与同专辑一致性
            </h3>
          <p class="mt-1 text-xs text-slate-500 dark:text-slate-400">
            调整国内与海外音乐数据库的匹配顺序，启用或禁用特定数据源
          </p>
        </div>

        <div
          class="flex cursor-pointer items-center gap-2 rounded-xl border border-pink-200 bg-pink-50 px-3 py-2 text-xs font-medium text-pink-800 dark:border-[#EC4899]/30 dark:bg-[#EC4899]/10 dark:text-pink-200"
          @click="form.preferSameAlbumSource = !form.preferSameAlbumSource"
        >
          <Sparkles class="h-4 w-4 text-[#DB2777] dark:text-[#EC4899]" />
          <span>同专辑优先使用同一刮削源</span>
          <CustomCheckbox
            v-model="form.preferSameAlbumSource"
            aria-label="同专辑优先使用同一刮削源"
            class="ml-1"
            @click.stop
          />
        </div>
      </div>

      <div class="mt-4 space-y-2">
        <div
          v-for="(sourceId, index) in form.sourcePriority"
          :key="sourceId"
          class="flex items-center justify-between gap-3 rounded-xl border border-slate-200 bg-slate-50/80 px-3.5 py-2.5 dark:border-white/[0.08] dark:bg-[#0F172A]/75"
        >
          <div class="flex min-w-0 items-center gap-3">
            <span
              class="font-mono-code flex h-6 w-6 shrink-0 items-center justify-center rounded-md bg-slate-200/80 text-xs font-semibold text-slate-700 dark:bg-white/[0.06] dark:text-slate-300"
            >
              {{ index + 1 }}
            </span>
            <button
              type="button"
              :aria-label="`切换启用 ${SCRAPER_SOURCE_MAP[sourceId]?.name}`"
              :class="[
                'flex h-5 w-5 shrink-0 cursor-pointer items-center justify-center rounded border transition-colors',
                form.enabledSources.includes(sourceId)
                  ? 'border-[#DB2777] bg-[#DB2777] text-white dark:border-[#EC4899] dark:bg-[#EC4899] dark:text-black'
                  : 'border-slate-300 bg-transparent text-transparent dark:border-white/20',
              ]"
              @click="toggleSource(sourceId)"
            >
              <Check class="h-3.5 w-3.5" />
            </button>
            <div class="min-w-0">
              <div class="flex flex-wrap items-center gap-2">
                <span class="text-sm font-medium text-slate-900 dark:text-white">
                  {{ SCRAPER_SOURCE_MAP[sourceId]?.name }}
                </span>
                <span
                  :class="[
                    'rounded-full px-2 py-0.5 text-[10px] font-medium',
                    SCRAPER_SOURCE_MAP[sourceId]?.region === 'cn'
                      ? 'bg-rose-100 text-rose-700 dark:bg-rose-500/15 dark:text-rose-300'
                      : 'bg-indigo-100 text-indigo-700 dark:bg-indigo-500/15 dark:text-indigo-300',
                  ]"
                >
                  {{ SCRAPER_SOURCE_MAP[sourceId]?.region === 'cn' ? '国内源' : '海外库' }}
                </span>
                <span
                  v-if="SCRAPER_SOURCE_MAP[sourceId]?.supportsLyrics"
                  class="rounded bg-slate-200/70 px-1.5 py-0.5 text-[10px] text-slate-600 dark:bg-white/[0.06] dark:text-slate-300"
                >
                  歌词
                </span>
                <span
                  v-if="SCRAPER_SOURCE_MAP[sourceId]?.supportsCover"
                  class="rounded bg-slate-200/70 px-1.5 py-0.5 text-[10px] text-slate-600 dark:bg-white/[0.06] dark:text-slate-300"
                >
                  封面
                </span>
              </div>
              <p class="mt-0.5 truncate text-xs text-slate-500 dark:text-slate-400">
                {{ SCRAPER_SOURCE_MAP[sourceId]?.description }}
              </p>
            </div>
          </div>

          <div class="flex shrink-0 items-center gap-1">
            <button
              type="button"
              aria-label="上移优先级"
              :disabled="index === 0"
              class="flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg border border-slate-200 bg-white text-slate-600 transition-colors hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-30 dark:border-white/[0.08] dark:bg-[#192134] dark:text-slate-300 dark:hover:bg-white/[0.1]"
              @click="moveSource(index, -1)"
            >
              <ArrowUp class="h-3.5 w-3.5" />
            </button>
            <button
              type="button"
              aria-label="下移优先级"
              :disabled="index === form.sourcePriority.length - 1"
              class="flex h-8 w-8 cursor-pointer items-center justify-center rounded-lg border border-slate-200 bg-white text-slate-600 transition-colors hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-30 dark:border-white/[0.08] dark:bg-[#192134] dark:text-slate-300 dark:hover:bg-white/[0.1]"
              @click="moveSource(index, 1)"
            >
              <ArrowDown class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>
      </div>

      <!-- Optional Discogs Token -->
      <div class="mt-4">
        <label
          for="discogsToken"
          class="mb-1.5 block text-xs font-medium text-slate-700 dark:text-slate-300"
        >
          Discogs Personal Access Token（可选，用于提高 Discogs 查询速率上限）
        </label>
        <input
          id="discogsToken"
          v-model="form.discogsToken"
          type="password"
          placeholder="留空也可使用公共限频接口"
          class="font-mono-code h-10 w-full rounded-lg border border-slate-200 bg-slate-50 px-3 text-sm text-slate-900 placeholder:text-slate-400 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-white dark:placeholder:text-slate-500"
        />
      </div>
    </section>
    </div>

    <!-- Section 5: Automation Pipeline -->
    <div v-else-if="activeSection === 'automation'" class="space-y-5">
      <!-- Master Switch & Runtime Status -->
      <section
        class="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
      >
        <div class="flex flex-wrap items-start justify-between gap-4">
          <div class="flex items-start gap-3">
            <div
              :class="[
                'flex h-10 w-10 shrink-0 items-center justify-center rounded-xl transition-colors',
                form.automation.enabled
                  ? 'bg-pink-50 text-[#DB2777] dark:bg-[#EC4899]/15 dark:text-[#EC4899]'
                  : 'bg-slate-100 text-slate-500 dark:bg-white/[0.06] dark:text-slate-400',
              ]"
            >
              <Bot class="h-5 w-5" />
            </div>
            <div>
              <div class="flex flex-wrap items-center gap-2">
                <h3 class="text-base font-semibold text-slate-900 dark:text-white">
                  自动化流水线
                </h3>
                <span
                  :class="[
                    'inline-flex items-center gap-1 rounded-full px-2 py-0.5 text-[11px] font-medium',
                    settingsStore.automationStatus.running
                      ? 'bg-pink-100 text-[#BE185D] dark:bg-[#EC4899]/20 dark:text-pink-200'
                      : settingsStore.automationStatus.enabled
                        ? 'bg-emerald-50 text-emerald-700 ring-1 ring-emerald-200/80 dark:bg-emerald-500/15 dark:text-emerald-300 dark:ring-emerald-500/30'
                        : 'bg-slate-100 text-slate-500 dark:bg-white/[0.06] dark:text-slate-400',
                  ]"
                >
                  <Loader2
                    v-if="settingsStore.automationStatus.running"
                    class="h-3 w-3 animate-spin"
                  />
                  {{
                    settingsStore.automationStatus.running
                      ? '正在执行'
                      : settingsStore.automationStatus.enabled
                        ? settingsStore.automationStatus.watching
                          ? '已开启 · 实时监听中'
                          : '已开启 · 待命'
                        : '已关闭'
                  }}
                </span>
              </div>
              <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
                开启总开关后，将按下方独立启用的阶段自动完成「检测新曲 → 刮削 → 整理」；修改配置后请点击右上角「保存设置」生效
              </p>
            </div>
          </div>

          <div class="flex items-center gap-3">
            <PopConfirm
              title="确认立即执行一次自动化流程？"
              description="将先保存当前自动化配置，然后按已启用的阶段立即执行一次检测、刮削与整理。"
              confirm-text="立即执行"
              variant="primary"
              placement="bottom-end"
              :disabled="!form.automation.enabled || settingsStore.runningAutomation"
              @confirm="handleRunAutomationNow"
            >
              <button
                type="button"
                :disabled="!form.automation.enabled || settingsStore.runningAutomation"
                class="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-3 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-40 dark:border-white/[0.12] dark:bg-[#0F172A] dark:text-slate-200 dark:hover:bg-white/[0.08]"
              >
                <Loader2
                  v-if="settingsStore.runningAutomation"
                  class="h-3.5 w-3.5 animate-spin text-[#DB2777] dark:text-[#EC4899]"
                />
                <Play v-else class="h-3.5 w-3.5 text-[#DB2777] dark:text-[#EC4899]" />
                <span>{{ settingsStore.runningAutomation ? '执行中...' : '立即执行一次' }}</span>
              </button>
            </PopConfirm>

            <button
              type="button"
              role="switch"
              :aria-checked="form.automation.enabled"
              aria-label="开启或关闭自动化"
              :class="[
                'relative inline-flex h-6 w-11 shrink-0 cursor-pointer items-center rounded-full transition-colors duration-200',
                form.automation.enabled
                  ? 'bg-[#DB2777] dark:bg-[#EC4899]'
                  : 'bg-slate-300 dark:bg-white/[0.16]',
              ]"
              @click="form.automation.enabled = !form.automation.enabled"
            >
              <span
                :class="[
                  'inline-block h-4.5 w-4.5 transform rounded-full bg-white shadow-xs transition-transform duration-200',
                  form.automation.enabled ? 'translate-x-5.5' : 'translate-x-1',
                ]"
              />
            </button>
          </div>
        </div>

        <!-- Runtime Status Bar -->
        <div
          class="mt-4 grid gap-3 rounded-xl border border-slate-200/90 bg-slate-50 p-3.5 text-xs sm:grid-cols-3 dark:border-white/[0.08] dark:bg-[#0F172A]/80"
        >
          <div class="min-w-0">
            <span class="text-[11px] text-slate-400">上次运行时间</span>
            <p class="mt-0.5 truncate font-mono-code text-slate-700 dark:text-slate-200">
              {{ formatAutomationTime(settingsStore.automationStatus.lastRunAt) }}
            </p>
          </div>
          <div class="min-w-0">
            <span class="text-[11px] text-slate-400">下次定时检测</span>
            <p class="mt-0.5 truncate font-mono-code text-slate-700 dark:text-slate-200">
              {{ formatAutomationTime(settingsStore.automationStatus.nextScheduledAt) }}
            </p>
          </div>
          <div class="min-w-0">
            <div class="flex items-center justify-between gap-2">
              <span class="text-[11px] text-slate-400">最近执行结果</span>
              <button
                type="button"
                title="刷新运行状态"
                class="cursor-pointer text-slate-400 transition-colors hover:text-slate-700 dark:hover:text-slate-200"
                @click="settingsStore.fetchAutomationStatus()"
              >
                <RefreshCw class="h-3 w-3" />
              </button>
            </div>
            <p
              :title="settingsStore.automationStatus.lastResult || '暂无执行记录'"
              class="mt-0.5 truncate text-slate-700 dark:text-slate-200"
            >
              {{ settingsStore.automationStatus.lastResult || '暂无执行记录' }}
            </p>
          </div>
        </div>
      </section>

      <!-- Step 1: Auto Scan -->
      <section
        :class="[
          'rounded-2xl border border-slate-200 bg-white p-5 shadow-xs transition-opacity dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none',
          !form.automation.enabled ? 'opacity-65' : '',
        ]"
      >
        <div class="flex items-start justify-between gap-4">
          <div class="flex items-start gap-3">
            <div
              class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-slate-100 text-slate-700 dark:bg-white/[0.06] dark:text-slate-200"
            >
              <Radar class="h-4.5 w-4.5" />
            </div>
            <div>
              <div class="flex items-center gap-2">
                <span
                  class="rounded bg-slate-100 px-1.5 py-0.5 text-[10px] font-semibold text-slate-600 dark:bg-white/[0.08] dark:text-slate-300"
                >
                  步骤 1
                </span>
                <h4 class="text-sm font-semibold text-slate-900 dark:text-white">
                  自动检测新曲入库
                </h4>
              </div>
              <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
                自动监听源目录或按固定间隔执行增量扫描，发现新音频文件与整轨 CUE 自动入库
              </p>
            </div>
          </div>

          <button
            type="button"
            role="switch"
            :aria-checked="form.automation.autoScan.enabled"
            aria-label="开启或关闭自动检测新曲入库"
            :class="[
              'relative inline-flex h-6 w-11 shrink-0 cursor-pointer items-center rounded-full transition-colors duration-200',
              form.automation.autoScan.enabled
                ? 'bg-[#DB2777] dark:bg-[#EC4899]'
                : 'bg-slate-300 dark:bg-white/[0.16]',
            ]"
            @click="form.automation.autoScan.enabled = !form.automation.autoScan.enabled"
          >
            <span
              :class="[
                'inline-block h-4.5 w-4.5 transform rounded-full bg-white shadow-xs transition-transform duration-200',
                form.automation.autoScan.enabled ? 'translate-x-5.5' : 'translate-x-1',
              ]"
            />
          </button>
        </div>

        <div
          v-if="form.automation.autoScan.enabled"
          class="mt-4 space-y-4 border-t border-slate-200/80 pt-4 dark:border-white/[0.08]"
        >
          <!-- Detection Mode -->
          <div>
            <p class="mb-2 text-xs font-medium text-slate-700 dark:text-slate-300">检测方式</p>
            <div class="grid gap-2.5 sm:grid-cols-3">
              <button
                v-for="m in autoScanModes"
                :key="m.id"
                type="button"
                :class="[
                  'cursor-pointer rounded-xl border p-3 text-left transition-all',
                  form.automation.autoScan.mode === m.id
                    ? 'border-[#DB2777] bg-pink-50/70 ring-1 ring-inset ring-[#DB2777]/35 dark:border-[#EC4899] dark:bg-[#EC4899]/12 dark:ring-[#EC4899]/40'
                    : 'border-slate-200 bg-slate-50 hover:border-slate-300 dark:border-white/[0.08] dark:bg-[#0F172A] dark:hover:border-white/[0.18]',
                ]"
                @click="form.automation.autoScan.mode = m.id"
              >
                <p class="text-xs font-semibold text-slate-900 dark:text-white">{{ m.title }}</p>
                <p class="mt-1 text-[11px] leading-relaxed text-slate-500 dark:text-slate-400">
                  {{ m.desc }}
                </p>
              </button>
            </div>
          </div>

          <!-- Timing Params -->
          <div class="grid gap-4 sm:grid-cols-2">
            <label v-if="form.automation.autoScan.mode !== 'watch'" class="block">
              <span class="mb-1.5 block text-xs font-medium text-slate-700 dark:text-slate-300">
                定时扫描间隔（分钟）
              </span>
              <input
                v-model.number="form.automation.autoScan.intervalMinutes"
                type="number"
                min="1"
                max="1440"
                class="h-10 w-full rounded-lg border border-slate-200 bg-slate-50 px-3 text-sm tabular-nums text-slate-900 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-white"
              />
              <span class="mt-1 block text-[11px] text-slate-400">
                每隔多少分钟扫描一次源目录（1 ~ 1440 分钟）
              </span>
            </label>

            <label v-if="form.automation.autoScan.mode !== 'poll'" class="block">
              <span class="mb-1.5 block text-xs font-medium text-slate-700 dark:text-slate-300">
                文件变更稳定等待时间（秒）
              </span>
              <input
                v-model.number="form.automation.autoScan.settleDelaySeconds"
                type="number"
                min="3"
                max="300"
                class="h-10 w-full rounded-lg border border-slate-200 bg-slate-50 px-3 text-sm tabular-nums text-slate-900 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-white"
              />
              <span class="mt-1 block text-[11px] text-slate-400">
                检测到新文件后等待几秒无新写入再触发，避免整张专辑未拷完提前扫描
              </span>
            </label>
          </div>

          <label
            class="flex cursor-pointer items-center gap-2.5 rounded-xl border border-slate-200/80 bg-slate-50 px-3.5 py-2.5 text-xs text-slate-700 dark:border-white/[0.08] dark:bg-[#0F172A] dark:text-slate-300"
          >
            <CustomCheckbox v-model="form.automation.autoScan.runOnStartup" />
            <span>后端服务启动时自动执行一次源目录检测</span>
          </label>
        </div>
      </section>

      <!-- Step 2: Auto Scrape -->
      <section
        :class="[
          'rounded-2xl border border-slate-200 bg-white p-5 shadow-xs transition-opacity dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none',
          !form.automation.enabled ? 'opacity-65' : '',
        ]"
      >
        <div class="flex items-start justify-between gap-4">
          <div class="flex items-start gap-3">
            <div
              class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-pink-50 text-[#DB2777] dark:bg-[#EC4899]/15 dark:text-[#EC4899]"
            >
              <Sparkles class="h-4.5 w-4.5" />
            </div>
            <div>
              <div class="flex items-center gap-2">
                <span
                  class="rounded bg-pink-50 px-1.5 py-0.5 text-[10px] font-semibold text-[#BE185D] dark:bg-[#EC4899]/15 dark:text-pink-300"
                >
                  步骤 2
                </span>
                <h4 class="text-sm font-semibold text-slate-900 dark:text-white">
                  自动刮削元数据
                </h4>
              </div>
              <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
                按已配置的刮削源优先级与勾选字段，自动为曲目匹配标签、专辑封面与歌词
              </p>
            </div>
          </div>

          <button
            type="button"
            role="switch"
            :aria-checked="form.automation.autoScrape.enabled"
            aria-label="开启或关闭自动刮削"
            :class="[
              'relative inline-flex h-6 w-11 shrink-0 cursor-pointer items-center rounded-full transition-colors duration-200',
              form.automation.autoScrape.enabled
                ? 'bg-[#DB2777] dark:bg-[#EC4899]'
                : 'bg-slate-300 dark:bg-white/[0.16]',
            ]"
            @click="form.automation.autoScrape.enabled = !form.automation.autoScrape.enabled"
          >
            <span
              :class="[
                'inline-block h-4.5 w-4.5 transform rounded-full bg-white shadow-xs transition-transform duration-200',
                form.automation.autoScrape.enabled ? 'translate-x-5.5' : 'translate-x-1',
              ]"
            />
          </button>
        </div>

        <div
          v-if="form.automation.autoScrape.enabled"
          class="mt-4 space-y-4 border-t border-slate-200/80 pt-4 dark:border-white/[0.08]"
        >
          <div class="grid gap-2.5 sm:grid-cols-2">
            <button
              type="button"
              :class="[
                'cursor-pointer rounded-xl border p-3 text-left transition-all',
                form.automation.autoScrape.scope === 'new_only'
                  ? 'border-[#DB2777] bg-pink-50/70 ring-1 ring-inset ring-[#DB2777]/35 dark:border-[#EC4899] dark:bg-[#EC4899]/12 dark:ring-[#EC4899]/40'
                  : 'border-slate-200 bg-slate-50 hover:border-slate-300 dark:border-white/[0.08] dark:bg-[#0F172A] dark:hover:border-white/[0.18]',
              ]"
              @click="form.automation.autoScrape.scope = 'new_only'"
            >
              <p class="text-xs font-semibold text-slate-900 dark:text-white">
                仅刮削本次新入库曲目
              </p>
              <p class="mt-1 text-[11px] leading-relaxed text-slate-500 dark:text-slate-400">
                仅对步骤 1 新发现入库的曲目执行自动刮削，不影响历史待刮削曲目
              </p>
            </button>

            <button
              type="button"
              :class="[
                'cursor-pointer rounded-xl border p-3 text-left transition-all',
                form.automation.autoScrape.scope === 'all_pending'
                  ? 'border-[#DB2777] bg-pink-50/70 ring-1 ring-inset ring-[#DB2777]/35 dark:border-[#EC4899] dark:bg-[#EC4899]/12 dark:ring-[#EC4899]/40'
                  : 'border-slate-200 bg-slate-50 hover:border-slate-300 dark:border-white/[0.08] dark:bg-[#0F172A] dark:hover:border-white/[0.18]',
              ]"
              @click="form.automation.autoScrape.scope = 'all_pending'"
            >
              <p class="text-xs font-semibold text-slate-900 dark:text-white">
                刮削全部待刮削曲目
              </p>
              <p class="mt-1 text-[11px] leading-relaxed text-slate-500 dark:text-slate-400">
                每次触发时自动处理曲库中所有处于「待刮削」状态的曲目
              </p>
            </button>
          </div>

          <div class="grid gap-4 sm:grid-cols-2">
            <label class="block">
              <span class="mb-1.5 block text-xs font-medium text-slate-700 dark:text-slate-300">
                单次最多刮削曲目数（0 表示不限制）
              </span>
              <input
                v-model.number="form.automation.autoScrape.maxPerRun"
                type="number"
                min="0"
                max="5000"
                class="h-10 w-full rounded-lg border border-slate-200 bg-slate-50 px-3 text-sm tabular-nums text-slate-900 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-white"
              />
              <span class="mt-1 block text-[11px] text-slate-400">
                控制单次任务向音乐平台发起的请求量，防止大批量导入时触发限频
              </span>
            </label>

            <div class="flex items-end">
              <label
                class="flex h-10 w-full cursor-pointer items-center gap-2.5 rounded-xl border border-slate-200/80 bg-slate-50 px-3.5 text-xs text-slate-700 dark:border-white/[0.08] dark:bg-[#0F172A] dark:text-slate-300"
              >
                <CustomCheckbox v-model="form.automation.autoScrape.skipFailed" />
                <span>跳过之前刮削失败的曲目（避免重复重试）</span>
              </label>
            </div>
          </div>
        </div>
      </section>

      <!-- Step 3: Auto Organize -->
      <section
        :class="[
          'rounded-2xl border border-slate-200 bg-white p-5 shadow-xs transition-opacity dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none',
          !form.automation.enabled ? 'opacity-65' : '',
        ]"
      >
        <div class="flex items-start justify-between gap-4">
          <div class="flex items-start gap-3">
            <div
              class="flex h-9 w-9 shrink-0 items-center justify-center rounded-lg bg-blue-50 text-[#2563EB] dark:bg-blue-500/15 dark:text-[#60A5FA]"
            >
              <FolderOutput class="h-4.5 w-4.5" />
            </div>
            <div>
              <div class="flex items-center gap-2">
                <span
                  class="rounded bg-blue-50 px-1.5 py-0.5 text-[10px] font-semibold text-blue-700 dark:bg-blue-500/15 dark:text-blue-300"
                >
                  步骤 3
                </span>
                <h4 class="text-sm font-semibold text-slate-900 dark:text-white">
                  自动整理归档
                </h4>
              </div>
              <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
                将满足质量条件的「待整理」曲目自动按命名模板整理到目标目录，低分曲目保留人工核对
              </p>
            </div>
          </div>

          <button
            type="button"
            role="switch"
            :aria-checked="form.automation.autoOrganize.enabled"
            aria-label="开启或关闭自动整理"
            :class="[
              'relative inline-flex h-6 w-11 shrink-0 cursor-pointer items-center rounded-full transition-colors duration-200',
              form.automation.autoOrganize.enabled
                ? 'bg-[#DB2777] dark:bg-[#EC4899]'
                : 'bg-slate-300 dark:bg-white/[0.16]',
            ]"
            @click="form.automation.autoOrganize.enabled = !form.automation.autoOrganize.enabled"
          >
            <span
              :class="[
                'inline-block h-4.5 w-4.5 transform rounded-full bg-white shadow-xs transition-transform duration-200',
                form.automation.autoOrganize.enabled ? 'translate-x-5.5' : 'translate-x-1',
              ]"
            />
          </button>
        </div>

        <div
          v-if="form.automation.autoOrganize.enabled"
          class="mt-4 space-y-4 border-t border-slate-200/80 pt-4 dark:border-white/[0.08]"
        >
          <!-- Organize Scope -->
          <div class="grid gap-2.5 sm:grid-cols-2">
            <button
              type="button"
              :class="[
                'cursor-pointer rounded-xl border p-3 text-left transition-all',
                form.automation.autoOrganize.scope === 'new_only'
                  ? 'border-[#DB2777] bg-pink-50/70 ring-1 ring-inset ring-[#DB2777]/35 dark:border-[#EC4899] dark:bg-[#EC4899]/12 dark:ring-[#EC4899]/40'
                  : 'border-slate-200 bg-slate-50 hover:border-slate-300 dark:border-white/[0.08] dark:bg-[#0F172A] dark:hover:border-white/[0.18]',
              ]"
              @click="form.automation.autoOrganize.scope = 'new_only'"
            >
              <p class="text-xs font-semibold text-slate-900 dark:text-white">
                仅整理本次新入库 / 新刮削曲目
              </p>
              <p class="mt-1 text-[11px] leading-relaxed text-slate-500 dark:text-slate-400">
                推荐：仅处理本次自动化刚入库或刚刮削的曲目，绝不误动历史未整理的存量曲目
              </p>
            </button>

            <button
              type="button"
              :class="[
                'cursor-pointer rounded-xl border p-3 text-left transition-all',
                form.automation.autoOrganize.scope === 'all_pending'
                  ? 'border-[#DB2777] bg-pink-50/70 ring-1 ring-inset ring-[#DB2777]/35 dark:border-[#EC4899] dark:bg-[#EC4899]/12 dark:ring-[#EC4899]/40'
                  : 'border-slate-200 bg-slate-50 hover:border-slate-300 dark:border-white/[0.08] dark:bg-[#0F172A] dark:hover:border-white/[0.18]',
              ]"
              @click="form.automation.autoOrganize.scope = 'all_pending'"
            >
              <p class="text-xs font-semibold text-slate-900 dark:text-white">
                整理全部待整理曲目
              </p>
              <p class="mt-1 text-[11px] leading-relaxed text-slate-500 dark:text-slate-400">
                每次触发时自动整理曲库中所有满足条件的「待整理」曲目
              </p>
            </button>
          </div>

          <!-- Min Match Score -->
          <div class="grid gap-4 sm:grid-cols-2">
            <div>
              <div class="mb-1.5 flex items-center justify-between text-xs">
                <span class="font-medium text-slate-700 dark:text-slate-300">
                  最低匹配度门槛
                </span>
                <span
                  class="rounded-full bg-pink-50 px-2 py-0.5 font-mono-code font-semibold text-[#BE185D] dark:bg-[#EC4899]/15 dark:text-pink-300"
                >
                  {{ form.automation.autoOrganize.minMatchScore }} 分
                </span>
              </div>
              <input
                v-model.number="form.automation.autoOrganize.minMatchScore"
                type="range"
                min="0"
                max="100"
                step="5"
                class="h-2 w-full cursor-pointer accent-[#DB2777] dark:accent-[#EC4899]"
              />
              <span class="mt-1 block text-[11px] text-slate-400">
                仅自动整理匹配度 ≥ 此分数的曲目（建议 75~85 分），低分曲目留给人工复核
              </span>
            </div>

            <label class="block">
              <span class="mb-1.5 block text-xs font-medium text-slate-700 dark:text-slate-300">
                单次最多整理曲目数（0 表示不限制）
              </span>
              <input
                v-model.number="form.automation.autoOrganize.maxPerRun"
                type="number"
                min="0"
                max="5000"
                class="h-10 w-full rounded-lg border border-slate-200 bg-slate-50 px-3 text-sm tabular-nums text-slate-900 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-white"
              />
              <span class="mt-1 block text-[11px] text-slate-400">
                限制每次自动化批处理的文件归档与写入数量
              </span>
            </label>
          </div>

          <div class="grid gap-3 sm:grid-cols-2">
            <label
              class="flex cursor-pointer items-center gap-2.5 rounded-xl border border-slate-200/80 bg-slate-50 px-3.5 py-2.5 text-xs text-slate-700 dark:border-white/[0.08] dark:bg-[#0F172A] dark:text-slate-300"
            >
              <CustomCheckbox v-model="form.automation.autoOrganize.requireCover" />
              <span>仅整理已获取到专辑封面的曲目</span>
            </label>

            <label
              class="flex cursor-pointer items-center gap-2.5 rounded-xl border border-slate-200/80 bg-slate-50 px-3.5 py-2.5 text-xs text-slate-700 dark:border-white/[0.08] dark:bg-[#0F172A] dark:text-slate-300"
            >
              <CustomCheckbox v-model="form.automation.autoOrganize.requireLyrics" />
              <span>仅整理已获取到歌词的曲目</span>
            </label>
          </div>
        </div>
      </section>
    </div>

    <!-- Section 6: About -->
    <div v-else-if="activeSection === 'about'" class="space-y-5">
      <!-- Brand Hero Card -->
      <section
        class="relative overflow-hidden rounded-2xl border border-slate-200 bg-white p-6 shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
      >
        <div
          aria-hidden="true"
          class="pointer-events-none absolute -top-16 -right-16 h-48 w-48 rounded-full bg-[#EC4899]/10 blur-3xl dark:bg-[#EC4899]/15"
        />
        <div class="relative flex flex-col gap-5 sm:flex-row sm:items-center sm:justify-between">
          <div class="flex items-center gap-4">
            <div
              class="flex h-14 w-14 shrink-0 items-center justify-center rounded-2xl bg-gradient-to-br from-[#EC4899] to-[#DB2777] text-white shadow-lg shadow-[#EC4899]/25"
            >
              <Disc3 class="h-8 w-8" />
            </div>
            <div>
              <div class="flex flex-wrap items-center gap-2.5">
                <h3 class="text-xl font-bold tracking-tight text-slate-900 dark:text-white">
                  SonicTag
                </h3>
                <span
                  class="font-mono-code inline-flex items-center rounded-full bg-pink-50 px-2.5 py-0.5 text-xs font-semibold text-[#BE185D] ring-1 ring-inset ring-pink-200 dark:bg-[#EC4899]/15 dark:text-[#F472B6] dark:ring-[#EC4899]/30"
                >
                  v{{ settingsStore.appVersion }}
                </span>
              </div>
              <p class="mt-1 text-sm text-slate-600 dark:text-slate-300">
                面向本地音乐曲库与 PT 保种场景的音乐元数据刮削与自动整理中心
              </p>
            </div>
          </div>
        </div>

        <p class="relative mt-4 text-xs leading-relaxed text-slate-500 dark:text-slate-400">
          SonicTag 致力于解决本地高解析度无损曲库标签杂乱、封面与歌词缺失、目录结构不规范以及 PT 做种目录无法直接修改源文件等痛点。通过增量扫描、多源聚合刮削、PT 安全硬链接整理与可精细配置的自动化流水线，让每一张专辑都井井有条。
        </p>
      </section>

      <!-- Core Features Grid -->
      <section class="grid gap-4 sm:grid-cols-2">
        <div
          class="card-lift rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
        >
          <div class="flex items-center gap-2.5">
            <div
              class="flex h-9 w-9 items-center justify-center rounded-xl bg-pink-50 text-[#DB2777] dark:bg-[#EC4899]/15 dark:text-[#EC4899]"
            >
              <Sparkles class="h-4.5 w-4.5" />
            </div>
            <h4 class="text-sm font-semibold text-slate-900 dark:text-white">
              多源聚合刮削
            </h4>
          </div>
          <p class="mt-2.5 text-xs leading-relaxed text-slate-500 dark:text-slate-400">
            聚合网易云音乐、QQ 音乐、酷狗、酷我、咪咕、MusicBrainz、Discogs、iTunes、Deezer 等多平台数据源，支持自定义优先级、繁简自动转换、多源候选比对及按字段精细控制。
          </p>
        </div>

        <div
          class="card-lift rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
        >
          <div class="flex items-center gap-2.5">
            <div
              class="flex h-9 w-9 items-center justify-center rounded-xl bg-emerald-50 text-emerald-600 dark:bg-emerald-500/15 dark:text-emerald-400"
            >
              <ShieldCheck class="h-4.5 w-4.5" />
            </div>
            <h4 class="text-sm font-semibold text-slate-900 dark:text-white">
              PT 保种安全整理
            </h4>
          </div>
          <p class="mt-2.5 text-xs leading-relaxed text-slate-500 dark:text-slate-400">
            硬链接模式零字节修改源文件，元数据以 Sidecar（.nfo / .lrc / cover.jpg）外置输出，100% 保护 PT 校验与做种；复制/移动模式支持内嵌写入音频标签，并支持一键撤销整理。
          </p>
        </div>

        <div
          class="card-lift rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
        >
          <div class="flex items-center gap-2.5">
            <div
              class="flex h-9 w-9 items-center justify-center rounded-xl bg-blue-50 text-blue-600 dark:bg-blue-500/15 dark:text-blue-400"
            >
              <Layers class="h-4.5 w-4.5" />
            </div>
            <h4 class="text-sm font-semibold text-slate-900 dark:text-white">
              增量扫描与 CUE 整轨
            </h4>
          </div>
          <p class="mt-2.5 text-xs leading-relaxed text-slate-500 dark:text-slate-400">
            支持常见无损与有损音频格式增量扫描；自动解析单文件整轨 CUE（兼容 UTF-8 / GB18030 / GBK），整理时可通过 ffmpeg 无损分轨而不改动原始文件。
          </p>
        </div>

        <div
          class="card-lift rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
        >
          <div class="flex items-center gap-2.5">
            <div
              class="flex h-9 w-9 items-center justify-center rounded-xl bg-amber-50 text-amber-600 dark:bg-amber-500/15 dark:text-amber-400"
            >
              <Bot class="h-4.5 w-4.5" />
            </div>
            <h4 class="text-sm font-semibold text-slate-900 dark:text-white">
              精细化自动化流水线
            </h4>
          </div>
          <p class="mt-2.5 text-xs leading-relaxed text-slate-500 dark:text-slate-400">
            支持独立开关控制自动监听新曲入库、自动刮削与自动整理，可灵活配置写入防抖、匹配度门槛及封面/歌词校验条件，全程记录逐曲任务日志。
          </p>
        </div>
      </section>

      <!-- Environment & Dependency Check -->
      <section
        class="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
      >
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="flex flex-wrap items-center gap-2.5">
            <div class="flex items-center gap-2">
              <Terminal class="h-4 w-4 text-[#DB2777] dark:text-[#EC4899]" />
              <h4 class="text-sm font-semibold text-slate-900 dark:text-white">
                运行环境与支持库检测
              </h4>
            </div>
            <span
              v-if="envSummary"
              :class="[
                'inline-flex items-center gap-1 rounded-full px-2.5 py-0.5 text-[11px] font-medium ring-1 ring-inset',
                envSummary.tone === 'ok'
                  ? 'bg-emerald-50 text-emerald-700 ring-emerald-200 dark:bg-emerald-500/15 dark:text-emerald-300 dark:ring-emerald-500/30'
                  : envSummary.tone === 'warn'
                    ? 'bg-amber-50 text-amber-700 ring-amber-200 dark:bg-amber-500/15 dark:text-amber-300 dark:ring-amber-500/30'
                    : 'bg-red-50 text-red-700 ring-red-200 dark:bg-red-500/15 dark:text-red-300 dark:ring-red-500/30',
              ]"
            >
              {{ envSummary.label }}
            </span>
            <span
              v-if="settingsStore.environmentInfo"
              class="font-mono-code rounded-md bg-slate-100 px-2 py-0.5 text-[11px] text-slate-500 dark:bg-white/[0.06] dark:text-slate-400"
            >
              {{ settingsStore.environmentInfo.platform }} · {{ settingsStore.environmentInfo.arch }}
            </span>
          </div>

          <button
            type="button"
            :disabled="settingsStore.checkingEnvironment"
            class="interactive-press inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-slate-50 px-3 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 disabled:opacity-50 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-slate-200 dark:hover:bg-white/[0.06]"
            @click="settingsStore.fetchEnvironment()"
          >
            <RefreshCw
              :class="['h-3.5 w-3.5', settingsStore.checkingEnvironment ? 'animate-spin' : '']"
            />
            {{ settingsStore.checkingEnvironment ? '检测中...' : '重新检测' }}
          </button>
        </div>

        <div
          v-if="settingsStore.checkingEnvironment && !settingsStore.environmentInfo"
          class="mt-4 flex items-center gap-2 rounded-xl border border-slate-200/80 bg-slate-50/70 px-4 py-6 text-xs text-slate-500 dark:border-white/[0.06] dark:bg-[#0F172A]/60 dark:text-slate-400"
        >
          <Loader2 class="h-4 w-4 animate-spin text-[#DB2777] dark:text-[#EC4899]" />
          正在检测系统运行环境与外部依赖...
        </div>

        <div v-else-if="settingsStore.environmentInfo" class="mt-4 divide-y divide-slate-200/80 overflow-hidden rounded-xl border border-slate-200/80 dark:divide-white/[0.06] dark:border-white/[0.08]">
          <div
            v-for="item in settingsStore.environmentInfo.checks"
            :key="item.id"
            class="flex flex-col gap-2 bg-slate-50/40 px-4 py-3 transition-colors hover:bg-slate-50 sm:flex-row sm:items-center sm:justify-between dark:bg-[#0F172A]/40 dark:hover:bg-[#0F172A]/80"
          >
            <div class="flex min-w-0 items-start gap-3">
              <CheckCircle2
                v-if="item.status === 'ok'"
                class="mt-0.5 h-4 w-4 shrink-0 text-emerald-600 dark:text-emerald-400"
              />
              <AlertTriangle
                v-else-if="item.status === 'warn'"
                class="mt-0.5 h-4 w-4 shrink-0 text-amber-500 dark:text-amber-400"
              />
              <XCircle
                v-else
                class="mt-0.5 h-4 w-4 shrink-0 text-red-500 dark:text-red-400"
              />

              <div class="min-w-0">
                <div class="flex flex-wrap items-center gap-2">
                  <span class="text-xs font-semibold text-slate-900 dark:text-white">
                    {{ item.name }}
                  </span>
                  <span
                    :class="[
                      'rounded px-1.5 py-0.5 text-[10px] font-medium',
                      item.required
                        ? 'bg-slate-200/80 text-slate-600 dark:bg-white/[0.08] dark:text-slate-300'
                        : 'bg-blue-50 text-blue-600 dark:bg-blue-500/15 dark:text-blue-300',
                    ]"
                  >
                    {{ item.required ? '必需' : '可选' }}
                  </span>
                </div>
                <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
                  {{ item.description }}
                </p>
                <p
                  v-if="item.path"
                  class="font-mono-code mt-0.5 truncate text-[11px] text-slate-400 dark:text-slate-500"
                  :title="item.path"
                >
                  路径：{{ item.path }}
                </p>
                <p
                  v-else-if="item.detail && item.status !== 'ok'"
                  class="mt-0.5 text-[11px] text-amber-600 dark:text-amber-400"
                >
                  {{ item.detail }}
                </p>
              </div>
            </div>

            <div class="flex shrink-0 items-center gap-2 pl-7 sm:pl-0">
              <span
                v-if="item.version"
                class="font-mono-code rounded-md border border-slate-200 bg-white px-2 py-0.5 text-[11px] font-medium text-slate-700 dark:border-white/[0.1] dark:bg-[#192134] dark:text-slate-200"
              >
                {{ item.version }}
              </span>
              <span
                v-else
                class="rounded-md bg-amber-50 px-2 py-0.5 text-[11px] font-medium text-amber-700 dark:bg-amber-500/15 dark:text-amber-300"
              >
                未安装
              </span>
            </div>
          </div>
        </div>
      </section>

      <!-- Technical Stack & Version Details -->
      <section
        class="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
      >
        <div class="flex items-center gap-2">
          <Cpu class="h-4 w-4 text-slate-400 dark:text-slate-500" />
          <h4 class="text-sm font-semibold text-slate-900 dark:text-white">项目与架构信息</h4>
        </div>

        <dl class="mt-4 grid gap-3 sm:grid-cols-2 lg:grid-cols-4">
          <div
            class="rounded-xl border border-slate-200/80 bg-slate-50/70 px-3.5 py-2.5 dark:border-white/[0.06] dark:bg-[#0F172A]/70"
          >
            <dt class="text-[11px] text-slate-400 dark:text-slate-500">当前版本</dt>
            <dd class="font-mono-code mt-0.5 text-sm font-semibold text-slate-900 dark:text-white">
              v{{ settingsStore.appVersion }}
            </dd>
          </div>
          <div
            class="rounded-xl border border-slate-200/80 bg-slate-50/70 px-3.5 py-2.5 dark:border-white/[0.06] dark:bg-[#0F172A]/70"
          >
            <dt class="text-[11px] text-slate-400 dark:text-slate-500">前端架构</dt>
            <dd class="mt-0.5 text-xs font-medium text-slate-800 dark:text-slate-200">
              Vue 3 · Pinia · Tailwind CSS v4
            </dd>
          </div>
          <div
            class="rounded-xl border border-slate-200/80 bg-slate-50/70 px-3.5 py-2.5 dark:border-white/[0.06] dark:bg-[#0F172A]/70"
          >
            <dt class="text-[11px] text-slate-400 dark:text-slate-500">后端服务</dt>
            <dd class="mt-0.5 text-xs font-medium text-slate-800 dark:text-slate-200">
              Node.js · TypeScript · Fastify
            </dd>
          </div>
          <div
            class="rounded-xl border border-slate-200/80 bg-slate-50/70 px-3.5 py-2.5 dark:border-white/[0.06] dark:bg-[#0F172A]/70"
          >
            <dt class="text-[11px] text-slate-400 dark:text-slate-500">数据存储</dt>
            <dd class="mt-0.5 text-xs font-medium text-slate-800 dark:text-slate-200">
              内置 SQLite（node:sqlite）
            </dd>
          </div>
        </dl>
      </section>
    </div>
        </div>
      </Transition>
    </div>

    <DirectoryPickerModal
      :open="pickerOpen"
      :initial-dir="form[pickerField]"
      :title="pickerField === 'sourceDir' ? '选择源目录' : '选择整理目录'"
      @close="pickerOpen = false"
      @select="handleDirSelected"
    />
  </div>
</template>
