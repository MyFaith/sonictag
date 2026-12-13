<script setup lang="ts">
import { computed, ref } from 'vue';
import {
  Disc3,
  CheckCircle2,
  AlertTriangle,
  XCircle,
  Loader2,
  ChevronRight,
  Sparkles,
  ExternalLink,
} from 'lucide-vue-next';
import type { AuditTrackItem, TrackMetadata } from '@sonictag/shared';
import CustomCheckbox from './ui/CustomCheckbox.vue';

const props = defineProps<{
  track: AuditTrackItem;
  checked: boolean;
  checking: boolean;
  aiConfigured: boolean;
}>();

const emit = defineEmits<{
  (e: 'toggle-check'): void;
  (e: 'run-audit'): void;
  (e: 'open-in-library'): void;
}>();

const coverBroken = ref(false);
const expanded = ref(false);

const effective = computed<TrackMetadata>(() => ({
  ...props.track.originalMeta,
  ...(props.track.scrapedMeta || {}),
}));

const targetFileName = computed(() => {
  const normalized = (props.track.targetRelativePath || '').replace(/\\/g, '/');
  const idx = normalized.lastIndexOf('/');
  return idx >= 0 ? normalized.slice(idx + 1) : normalized;
});

const fileNameChanged = computed(() => props.track.fileName !== targetFileName.value);

interface CompareRow {
  key: string;
  label: string;
  orig: string;
  target: string;
  changed: boolean;
  convertedOnly: boolean;
  isReferenceOnly?: boolean;
  mono?: boolean;
}

const compareRows = computed<CompareRow[]>(() => {
  const o = props.track.originalMeta;
  const t = effective.value;
  const fmt = (v: unknown) => (v === undefined || v === null || v === '' ? '—' : String(v));
  const changedSet = props.track.changedTagFields
    ? new Set(props.track.changedTagFields)
    : null;
  const rows: CompareRow[] = [
    {
      key: 'fileName',
      label: '文件名',
      orig: props.track.fileName || '—',
      target: targetFileName.value || '—',
      changed: false,
      convertedOnly: false,
      isReferenceOnly: true,
      mono: true,
    },
  ];
  const tagDefs: Array<{ key: string; label: string; orig: string; target: string }> = [
    { key: 'title', label: '标题', orig: fmt(o.title), target: fmt(t.title) },
    { key: 'artist', label: '艺术家', orig: fmt(o.artist), target: fmt(t.artist) },
    { key: 'albumArtist', label: '专辑艺人', orig: fmt(o.albumArtist), target: fmt(t.albumArtist) },
    { key: 'album', label: '专辑', orig: fmt(o.album), target: fmt(t.album) },
    { key: 'year', label: '年份', orig: fmt(o.year), target: fmt(t.year) },
    { key: 'trackNumber', label: '音轨', orig: fmt(o.trackNumber), target: fmt(t.trackNumber) },
    { key: 'discNumber', label: '碟号', orig: fmt(o.discNumber), target: fmt(t.discNumber) },
    { key: 'genre', label: '流派', orig: fmt(o.genre), target: fmt(t.genre) },
  ];
  for (const d of tagDefs) {
    const changed = changedSet ? changedSet.has(d.key) : d.orig !== d.target;
    const convertedOnly = !changed && d.orig !== d.target;
    rows.push({ ...d, changed, convertedOnly });
  }
  return rows;
});

const changedTagCount = computed(
  () => compareRows.value.filter((r) => r.key !== 'fileName' && r.changed).length
);

const auditChecks = computed(() =>
  (props.track.aiAudit?.checks || []).filter((c) => c.field !== 'fileName')
);

// Only surface genuine warnings/errors (prioritize error over warn, exclude filename rename)
const problemChecks = computed(() => {
  const list = auditChecks.value.filter((c) => c.status !== 'ok');
  return [...list].sort((a, b) => (a.status === 'error' ? -1 : b.status === 'error' ? 1 : 0));
});

const hasProblems = computed(() => {
  if (!props.track.aiAudit) return false;
  return (
    props.track.aiAudit.accuracy < 90 ||
    problemChecks.value.length > 0 ||
    props.track.aiAudit.issues.length > 0
  );
});

const lyricsHead = computed(() => {
  const raw = effective.value.lyrics;
  if (!raw?.trim()) return '';
  const lines: string[] = [];
  for (const line of raw.split(/\r?\n/)) {
    const trimmed = line.trim();
    if (
      !trimmed ||
      /^\[(?:ti|ar|al|by|offset|re|ve|id|hash|sign|qq|total|language|kana|tool):[^\]]*\]$/i.test(
        trimmed
      )
    ) {
      continue;
    }
    const text = trimmed.replace(/\[\d{1,3}:\d{2}(?:\.\d{1,3})?\]/g, '').trim();
    if (!text) continue;
    lines.push(text);
    if (lines.length >= 2) break;
  }
  return lines.join(' / ');
});

const accuracyBadgeClass = computed(() => {
  if (!props.track.aiAudit) {
    return 'border-slate-200 bg-slate-100 text-slate-600 dark:border-white/[0.1] dark:bg-white/[0.06] dark:text-slate-300';
  }
  if (props.track.aiAudit.accuracy >= 90) {
    return 'border-emerald-200 bg-emerald-50 text-emerald-700 dark:border-emerald-500/30 dark:bg-emerald-500/15 dark:text-emerald-300';
  }
  if (props.track.aiAudit.accuracy >= 70) {
    return 'border-amber-200 bg-amber-50 text-amber-800 dark:border-amber-500/30 dark:bg-amber-500/15 dark:text-amber-300';
  }
  return 'border-red-200 bg-red-50 text-red-700 dark:border-red-500/30 dark:bg-red-500/15 dark:text-red-300';
});

const leftAccentBorder = computed(() => {
  if (!props.track.aiAudit) return 'border-l-transparent';
  if (props.track.aiAudit.accuracy >= 90 && problemChecks.value.length === 0) {
    return 'border-l-emerald-500/70';
  }
  if (props.track.aiAudit.accuracy >= 70) return 'border-l-amber-500';
  return 'border-l-red-500';
});

function onDetailEnter(el: Element, done: () => void) {
  const node = el as HTMLElement;
  const targetHeight = node.scrollHeight;
  node.style.overflow = 'hidden';
  node.style.contain = 'layout style';
  const anim = node.animate(
    [
      { height: '0px', opacity: 0 },
      { height: `${targetHeight}px`, opacity: 1 },
    ],
    {
      duration: 240,
      easing: 'cubic-bezier(0.22, 1, 0.36, 1)',
    }
  );
  anim.onfinish = () => {
    node.style.overflow = '';
    node.style.contain = '';
    done();
  };
  anim.oncancel = () => {
    node.style.overflow = '';
    node.style.contain = '';
    done();
  };
}

function onDetailLeave(el: Element, done: () => void) {
  const node = el as HTMLElement;
  const startHeight = node.scrollHeight;
  node.style.overflow = 'hidden';
  node.style.contain = 'layout style';
  const anim = node.animate(
    [
      { height: `${startHeight}px`, opacity: 1 },
      { height: '0px', opacity: 0 },
    ],
    {
      duration: 160,
      easing: 'cubic-bezier(0.4, 0, 1, 1)',
    }
  );
  anim.onfinish = () => {
    node.style.overflow = '';
    node.style.contain = '';
    done();
  };
  anim.oncancel = () => {
    node.style.overflow = '';
    node.style.contain = '';
    done();
  };
}
</script>

<template>
  <div
    :class="[
      'border-l-3 px-4 py-3 transition-colors hover:bg-slate-50/70 dark:hover:bg-white/[0.02]',
      leftAccentBorder,
    ]"
  >
    <!-- Main Compact Row -->
    <div class="flex flex-col gap-2.5 lg:flex-row lg:items-center lg:justify-between">
      <div class="flex min-w-0 flex-1 items-center gap-3">
        <CustomCheckbox
          :model-value="checked"
          :aria-label="`勾选 ${track.fileName}`"
          @update:model-value="emit('toggle-check')"
        />

        <!-- Cover Thumbnail with status indicator -->
        <div class="relative h-11 w-11 shrink-0">
          <div
            class="h-full w-full overflow-hidden rounded-lg border border-slate-200 bg-slate-100 dark:border-white/[0.1] dark:bg-[#0F172A]"
          >
            <img
              v-if="effective.coverUrl && !coverBroken"
              :src="effective.coverUrl"
              :alt="effective.album || track.fileName"
              loading="lazy"
              decoding="async"
              class="h-full w-full object-cover"
              @error="coverBroken = true"
            />
            <div v-else class="flex h-full w-full items-center justify-center">
              <Disc3 class="h-5 w-5 text-slate-400 dark:text-slate-500" />
            </div>
          </div>
          <span
            v-if="!effective.coverUrl || coverBroken"
            title="封面缺失或失效"
            class="absolute -right-1 -bottom-1 h-3 w-3 rounded-full border-2 border-white bg-red-500 dark:border-[#192134]"
          />
        </div>

        <!-- Core Info: 2 clean lines -->
        <div class="min-w-0 flex-1 space-y-1">
          <!-- Line 1: Title + Accuracy + Key Problem Badges (at-a-glance!) -->
          <div class="flex flex-wrap items-center gap-2">
            <span class="truncate text-sm font-semibold text-slate-900 dark:text-white">
              {{ effective.title || track.fileName }}
            </span>

            <span
              :class="[
                'inline-flex shrink-0 items-center gap-1 rounded-full border px-2 py-0.5 text-xs font-semibold tabular-nums',
                accuracyBadgeClass,
              ]"
            >
              <template v-if="track.aiAudit">
                {{ track.aiAudit.accuracy }}% · {{ track.aiAudit.verdict }}
              </template>
              <template v-else>未核对</template>
            </span>

            <span
              v-if="track.isAuditStale"
              class="shrink-0 rounded-full bg-amber-100 px-2 py-0.5 text-[11px] font-medium text-amber-800 dark:bg-amber-500/20 dark:text-amber-300"
            >
              已变更
            </span>

            <!-- Surface only problematic fields as crisp tags right on line 1 -->
            <template v-if="problemChecks.length > 0">
              <span
                v-for="chk in problemChecks.slice(0, 3)"
                :key="chk.field"
                :title="chk.detail"
                :class="[
                  'inline-flex shrink-0 items-center gap-1 rounded-md px-1.5 py-0.5 text-[11px] font-medium',
                  chk.status === 'error'
                    ? 'bg-red-100 text-red-700 dark:bg-red-500/20 dark:text-red-300'
                    : 'bg-amber-100 text-amber-800 dark:bg-amber-500/20 dark:text-amber-200',
                ]"
              >
                <XCircle v-if="chk.status === 'error'" class="h-3 w-3" />
                <AlertTriangle v-else class="h-3 w-3" />
                <span>{{ chk.label }}异常</span>
              </span>
            </template>
          </div>

          <!-- Line 2: Filename + Tag Diff Summary -->
          <div class="flex flex-wrap items-center gap-x-2.5 gap-y-1 text-xs text-slate-500 dark:text-slate-400">
            <span
              class="font-mono-code max-w-[320px] truncate"
              :title="track.fileName"
            >
              {{ track.fileName }}
            </span>

            <span
              v-if="changedTagCount > 0"
              class="shrink-0 text-[11px] font-medium text-amber-700 dark:text-amber-300"
            >
              · {{ changedTagCount }} 项标签变动
            </span>

            <span
              v-if="!effective.lyrics?.trim()"
              class="shrink-0 text-[11px] text-slate-400 dark:text-slate-500"
            >
              · 无歌词
            </span>
          </div>

          <!-- Line 3 (only if audited): Single clean conclusion bar -->
          <p
            v-if="track.aiAudit"
            :class="[
              'text-xs leading-relaxed',
              hasProblems
                ? 'font-medium text-amber-800 dark:text-amber-200'
                : 'text-slate-600 dark:text-slate-300',
            ]"
          >
            {{
              track.aiAudit.issues.length > 0
                ? track.aiAudit.issues.join('；')
                : track.aiAudit.summary
            }}
          </p>
        </div>
      </div>

      <!-- Compact Right Actions -->
      <div class="flex shrink-0 items-center gap-1.5">
        <button
          type="button"
          :disabled="!aiConfigured || checking"
          class="interactive-press inline-flex h-8 cursor-pointer items-center gap-1 rounded-lg border border-pink-200 bg-pink-50 px-2.5 text-xs font-medium text-[#BE185D] transition-colors hover:bg-pink-100 disabled:cursor-not-allowed disabled:opacity-45 dark:border-[#EC4899]/30 dark:bg-[#EC4899]/15 dark:text-pink-200 dark:hover:bg-[#EC4899]/25"
          @click="emit('run-audit')"
        >
          <Loader2 v-if="checking" class="h-3.5 w-3.5 animate-spin" />
          <Sparkles v-else class="h-3.5 w-3.5" />
          <span>{{ checking ? '核对中...' : track.aiAudit ? '重查' : 'AI 核对' }}</span>
        </button>

        <button
          type="button"
          title="在当前页右侧面板修改标签、切换封面或重新刮削"
          class="interactive-press inline-flex h-8 cursor-pointer items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 dark:border-white/[0.1] dark:bg-white/[0.05] dark:text-slate-200 dark:hover:bg-white/[0.1]"
          @click="emit('open-in-library')"
        >
          <ExternalLink class="h-3.5 w-3.5" />
          <span>处理</span>
        </button>

        <button
          type="button"
          :title="expanded ? '收起详细对比' : '展开全部标签与核对详情'"
          class="interactive-press inline-flex h-8 cursor-pointer items-center gap-0.5 rounded-lg border border-slate-200 bg-white px-2 text-xs text-slate-600 transition-colors hover:bg-slate-100 dark:border-white/[0.1] dark:bg-white/[0.05] dark:text-slate-300 dark:hover:bg-white/[0.1]"
          @click="expanded = !expanded"
        >
          <ChevronRight
            :class="[
              'h-3.5 w-3.5 transition-transform duration-300 ease-[cubic-bezier(0.34,1.56,0.64,1)]',
              expanded ? 'rotate-90 text-[#DB2777] dark:text-[#EC4899]' : '',
            ]"
          />
          <span>详情</span>
        </button>
      </div>
    </div>

    <!-- Expanded Details Panel with Smooth WAAPI Non-linear Transition (mounted on demand) -->
    <Transition :css="false" @enter="onDetailEnter" @leave="onDetailLeave">
      <div v-if="expanded">
        <div class="pt-3">
        <div
          class="space-y-3 rounded-xl border border-slate-200/80 bg-slate-50/70 p-3 dark:border-white/[0.08] dark:bg-[#0F172A]/60"
        >
      <!-- Changed Tag Chips + Lyrics & Cover status -->
      <div class="flex flex-wrap items-center gap-2 text-xs">
        <span class="font-medium text-slate-600 dark:text-slate-300">封面：</span>
        <span
          :class="
            !effective.coverUrl || coverBroken
              ? 'font-medium text-red-600 dark:text-red-400'
              : 'text-emerald-600 dark:text-emerald-400'
          "
        >
          {{ effective.coverUrl ? (coverBroken ? '链接失效' : '正常') : '缺失' }}
        </span>
        <span class="text-slate-300 dark:text-slate-600">|</span>
        <span class="font-medium text-slate-600 dark:text-slate-300">歌词开头：</span>
        <span class="text-slate-500 dark:text-slate-400">
          {{ lyricsHead || '无歌词' }}
        </span>
      </div>

      <!-- Full Filename & Tag Diff Table -->
      <div
        class="overflow-hidden rounded-lg border border-slate-200 bg-white text-xs dark:border-white/[0.08] dark:bg-[#192134]"
      >
        <table class="w-full text-left">
          <thead
            class="bg-slate-100/80 text-slate-500 dark:bg-white/[0.04] dark:text-slate-400"
          >
            <tr>
              <th class="w-24 whitespace-nowrap px-3 py-1.5 font-medium">字段</th>
              <th class="px-3 py-1.5 font-medium">原本信息</th>
              <th class="px-3 py-1.5 font-medium">整理后信息</th>
              <th class="w-24 whitespace-nowrap px-3 py-1.5 font-medium">状态</th>
            </tr>
          </thead>
          <tbody class="divide-y divide-slate-100 dark:divide-white/[0.06]">
            <tr
              v-for="row in compareRows"
              :key="row.key"
              :class="row.changed ? 'bg-amber-50/70 dark:bg-amber-500/[0.08]' : ''"
            >
              <td class="px-3 py-1.5 font-medium text-slate-700 dark:text-slate-200">
                {{ row.label }}
              </td>
              <td
                :class="[
                  'px-3 py-1.5 text-slate-500 dark:text-slate-400',
                  row.mono ? 'font-mono-code break-all' : '',
                ]"
              >
                {{ row.orig }}
              </td>
              <td
                :class="[
                  'px-3 py-1.5',
                  row.mono ? 'font-mono-code break-all' : '',
                  row.changed
                    ? 'font-semibold text-[#BE185D] dark:text-pink-300'
                    : 'text-slate-600 dark:text-slate-300',
                ]"
              >
                {{ row.target }}
              </td>
              <td class="whitespace-nowrap px-3 py-1.5">
                <span
                  v-if="row.isReferenceOnly"
                  class="text-[11px] text-slate-400 dark:text-slate-500"
                >
                  {{ fileNameChanged ? '按模板命名' : '一致' }}
                </span>
                <span
                  v-else-if="row.changed"
                  class="inline-block whitespace-nowrap rounded bg-amber-200/80 px-1.5 py-0.5 text-[11px] font-semibold text-amber-900 dark:bg-amber-500/25 dark:text-amber-200"
                >
                  有差异
                </span>
                <span
                  v-else-if="row.convertedOnly"
                  class="text-[11px] text-emerald-600 dark:text-emerald-400"
                >
                  一致（已转简）
                </span>
                <span v-else class="text-[11px] text-slate-400">一致</span>
              </td>
            </tr>
          </tbody>
        </table>
      </div>

      <!-- AI Per-Field Audit Checks -->
      <div v-if="track.aiAudit && auditChecks.length > 0" class="space-y-2">
        <p class="text-xs font-medium text-slate-600 dark:text-slate-300">
          AI 总结：{{ track.aiAudit.summary }}
        </p>
        <div class="grid grid-cols-1 gap-1.5 sm:grid-cols-2 lg:grid-cols-3">
          <div
            v-for="chk in auditChecks"
            :key="chk.field"
            :class="[
              'flex items-start gap-1.5 rounded-lg border px-2.5 py-1.5 text-xs',
              chk.status === 'error'
                ? 'border-red-200 bg-red-50 dark:border-red-500/30 dark:bg-red-500/10'
                : chk.status === 'warn'
                  ? 'border-amber-200 bg-amber-50 dark:border-amber-500/30 dark:bg-amber-500/10'
                  : 'border-slate-200/70 bg-white dark:border-white/[0.06] dark:bg-[#192134]',
            ]"
          >
            <CheckCircle2
              v-if="chk.status === 'ok'"
              class="mt-0.5 h-3.5 w-3.5 shrink-0 text-emerald-500"
            />
            <AlertTriangle
              v-else-if="chk.status === 'warn'"
              class="mt-0.5 h-3.5 w-3.5 shrink-0 text-amber-500"
            />
            <XCircle v-else class="mt-0.5 h-3.5 w-3.5 shrink-0 text-red-500" />
            <div class="min-w-0">
              <span class="font-medium text-slate-700 dark:text-slate-200">
                {{ chk.label }}：
              </span>
              <span class="text-slate-500 dark:text-slate-400">
                {{ chk.detail }}
              </span>
            </div>
          </div>
        </div>
      </div>
        </div>
        </div>
      </div>
    </Transition>
  </div>
</template>
