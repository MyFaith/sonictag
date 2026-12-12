<script setup lang="ts">
import { onMounted, ref, watch } from 'vue';
import {
  Activity,
  CheckCircle2,
  AlertCircle,
  Loader2,
  RefreshCw,
  Trash2,
  ChevronDown,
  ChevronRight,
  Database,
  Music2,
  FolderOutput,
  FileCheck2,
} from 'lucide-vue-next';
import { useLibraryStore } from '../stores/library';
import PopConfirm from '../components/ui/PopConfirm.vue';

const library = useLibraryStore();

const expandedTaskIds = ref<Set<string>>(new Set());
const autoExpandedOnce = ref(false);

onMounted(() => {
  library.fetchTasks();
  library.fetchActiveTasks();
});

// Auto-expand the newest task that has detailed logs on initial load
watch(
  () => library.tasks,
  (tasks) => {
    if (!autoExpandedOnce.value && tasks.length > 0) {
      const firstWithDetails = tasks.find((t) => t.details && t.details.length > 0);
      if (firstWithDetails) {
        expandedTaskIds.value = new Set([firstWithDetails.id]);
        autoExpandedOnce.value = true;
      }
    }
  },
  { immediate: true }
);

function toggleExpand(taskId: string) {
  const next = new Set(expandedTaskIds.value);
  if (next.has(taskId)) {
    next.delete(taskId);
  } else {
    next.add(taskId);
  }
  expandedTaskIds.value = next;
}

const typeLabels: Record<string, string> = {
  scan: '扫描',
  scrape: '刮削',
  organize: '整理',
  audit: 'AI 核对',
};

const organizeModeLabels: Record<string, string> = {
  copy: '复制',
  move: '移动',
  hardlink: '硬链接',
};

const writeModeLabels: Record<string, string> = {
  sidecar: '外置文件 (PT安全)',
  embedded: '内嵌写入音频',
};

function activeTaskTheme(type: string) {
  if (type === 'organize') {
    return {
      badgeCls:
        'bg-blue-50 text-blue-700 ring-1 ring-blue-200/80 dark:bg-blue-500/15 dark:text-blue-300 dark:ring-blue-500/30',
      iconCls: 'text-[#2563EB] dark:text-[#3B82F6]',
      barCls: 'bg-[#2563EB] dark:bg-[#3B82F6]',
    };
  }
  if (type === 'scan') {
    return {
      badgeCls:
        'bg-slate-100 text-slate-700 ring-1 ring-slate-200 dark:bg-white/[0.08] dark:text-slate-200 dark:ring-white/[0.12]',
      iconCls: 'text-slate-600 dark:text-slate-300',
      barCls: 'bg-slate-600 dark:bg-slate-300',
    };
  }
  return {
    badgeCls:
      'bg-pink-50 text-[#BE185D] ring-1 ring-pink-200/80 dark:bg-[#EC4899]/15 dark:text-pink-300 dark:ring-[#EC4899]/30',
    iconCls: 'text-[#DB2777] dark:text-[#EC4899]',
    barCls: 'bg-[#DB2777] dark:bg-[#EC4899]',
  };
}

function formatTime(iso: string | null): string {
  if (!iso) return '进行中';
  return new Date(iso).toLocaleString('zh-CN', { hour12: false });
}

function formatShortTime(iso: string): string {
  return new Date(iso).toLocaleTimeString('zh-CN', { hour12: false });
}
</script>

<template>
  <div class="mx-auto flex h-full min-h-0 w-full max-w-5xl flex-col gap-5">
    <div class="flex shrink-0 items-center justify-between">
      <div>
        <h2 class="text-xl font-semibold tracking-tight text-slate-900 dark:text-white">
          任务日志
        </h2>
        <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
          实时查看进行中任务及每首曲目的详细刮削字段、刮削源链路与整理产物
        </p>
      </div>
      <div class="flex items-center gap-2">
        <button
          type="button"
          class="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-lg border border-slate-200 bg-white px-3 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 dark:border-white/[0.1] dark:bg-[#192134] dark:text-slate-200 dark:hover:bg-white/[0.08]"
          @click="library.fetchTasks()"
        >
          <RefreshCw class="h-3.5 w-3.5" />
          刷新
        </button>
        <PopConfirm
          title="确认清理所有历史任务日志？"
          description="将永久清空已完成与失败的历史任务记录，正在运行中的任务会保留。"
          confirm-text="确认清理"
          variant="danger"
          placement="bottom-end"
          :disabled="library.tasks.length === 0"
          @confirm="library.clearTasks()"
        >
          <button
            type="button"
            :disabled="library.tasks.length === 0"
            class="inline-flex h-9 cursor-pointer items-center gap-1.5 rounded-lg border border-red-200 bg-red-50 px-3 text-xs font-medium text-red-700 transition-colors hover:bg-red-100 disabled:cursor-not-allowed disabled:opacity-40 dark:border-red-500/25 dark:bg-red-500/10 dark:text-red-300 dark:hover:bg-red-500/20"
          >
            <Trash2 class="h-3.5 w-3.5" />
            清理日志
          </button>
        </PopConfirm>
      </div>
    </div>

    <!-- Locally Scrollable Task List -->
    <div class="min-h-0 flex-1 space-y-3 overflow-y-auto px-0.5 pb-4">
      <!-- Active Running Tasks -->
      <div
        v-for="act in library.activeTasks"
        :key="act.taskId"
        class="rounded-xl border border-slate-200 bg-white p-4 shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
      >
        <div class="flex items-center justify-between gap-2">
          <div class="flex items-center gap-2">
            <span
              :class="[
                'inline-flex items-center gap-1.5 rounded-md px-2 py-0.5 text-[11px] font-medium',
                activeTaskTheme(act.type).badgeCls,
              ]"
            >
              <Loader2 :class="['h-3 w-3 animate-spin', activeTaskTheme(act.type).iconCls]" />
              {{ act.scope === 'single' ? '单曲' : '批量' }}{{ typeLabels[act.type] || act.type }} ·
              进行中
            </span>
          </div>
          <span
            v-if="act.total > 0"
            class="font-mono-code text-xs tabular-nums text-slate-600 dark:text-slate-300"
          >
            {{ act.current }} / {{ act.total }} ·
            {{ Math.min(100, Math.round((act.current / act.total) * 100)) }}%
          </span>
        </div>
        <p class="mt-2 text-sm font-medium text-slate-900 dark:text-white">{{ act.message }}</p>
        <div
          class="mt-2.5 h-1.5 w-full overflow-hidden rounded-full bg-slate-100 dark:bg-white/[0.06]"
        >
          <div
            v-if="act.total > 0"
            :class="[
              'progress-sweep h-full rounded-full transition-all duration-300 ease-out',
              activeTaskTheme(act.type).barCls,
            ]"
            :style="{ width: `${Math.min(100, Math.round((act.current / act.total) * 100))}%` }"
          />
          <div
            v-else
            :class="['animate-indeterminate h-full w-1/3 rounded-full', activeTaskTheme(act.type).barCls]"
          />
        </div>
      </div>

      <!-- Empty State -->
      <div
        v-if="library.tasks.length === 0 && library.activeTasks.length === 0"
        class="flex flex-col items-center justify-center rounded-2xl border border-slate-200 bg-white py-16 text-center dark:border-white/[0.08] dark:bg-[#192134]"
      >
        <Activity class="h-8 w-8 text-slate-300 dark:text-slate-600" />
        <p class="mt-3 text-sm text-slate-600 dark:text-slate-300">暂无任务执行记录</p>
      </div>

      <!-- Historical Task Cards with Expandable Detailed Logs -->
      <div
        v-for="task in library.tasks"
        :key="task.id"
        class="overflow-hidden rounded-xl border border-slate-200 bg-white shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
      >
        <!-- Task Header Row -->
        <div
          :class="[
            'flex flex-wrap items-center justify-between gap-3 p-4 transition-colors',
            task.details?.length
              ? 'cursor-pointer hover:bg-slate-50/80 dark:hover:bg-white/[0.02]'
              : '',
          ]"
          @click="task.details?.length ? toggleExpand(task.id) : undefined"
        >
          <div class="flex min-w-0 items-start gap-3">
            <div class="mt-0.5 shrink-0">
              <CheckCircle2
                v-if="task.status === 'completed'"
                class="h-4.5 w-4.5 text-emerald-600 dark:text-emerald-400"
              />
              <AlertCircle
                v-else-if="task.status === 'failed'"
                class="h-4.5 w-4.5 text-red-600 dark:text-red-400"
              />
              <Loader2
                v-else
                class="h-4.5 w-4.5 animate-spin text-[#DB2777] dark:text-[#EC4899]"
              />
            </div>
            <div class="min-w-0">
              <div class="flex flex-wrap items-center gap-2">
                <span
                  :class="[
                    'rounded-md px-2 py-0.5 text-[11px] font-medium',
                    activeTaskTheme(task.type).badgeCls,
                  ]"
                >
                  {{ typeLabels[task.type] || task.type }}
                </span>
                <span class="text-xs text-slate-500 dark:text-slate-400">
                  {{ formatTime(task.startedAt) }}
                </span>
                <span
                  v-if="task.details?.length"
                  class="rounded-md bg-slate-100 px-1.5 py-0.5 text-[10px] font-medium text-slate-600 dark:bg-white/[0.08] dark:text-slate-300"
                >
                  {{ task.details.length }} 条明细
                </span>
              </div>
              <p class="mt-1.5 text-sm font-medium text-slate-900 dark:text-white">
                {{ task.summary }}
              </p>
            </div>
          </div>

          <div class="flex shrink-0 items-center gap-3 text-xs tabular-nums">
            <span class="text-slate-500 dark:text-slate-400">处理 {{ task.processed }}</span>
            <span class="text-emerald-600 dark:text-emerald-400">成功 {{ task.succeeded }}</span>
            <span v-if="task.failed > 0" class="text-red-600 dark:text-red-400">
              失败 {{ task.failed }}
            </span>
            <button
              v-if="task.details?.length"
              type="button"
              :aria-expanded="expandedTaskIds.has(task.id)"
              class="inline-flex items-center gap-1 rounded-md border border-slate-200 bg-slate-50 px-2 py-1 text-[11px] font-medium text-slate-600 transition-colors hover:bg-slate-100 dark:border-white/[0.1] dark:bg-white/[0.04] dark:text-slate-300 dark:hover:bg-white/[0.08]"
              @click.stop="toggleExpand(task.id)"
            >
              <span>{{ expandedTaskIds.has(task.id) ? '收起明细' : '查看明细' }}</span>
              <ChevronDown
                v-if="expandedTaskIds.has(task.id)"
                class="h-3.5 w-3.5"
              />
              <ChevronRight v-else class="h-3.5 w-3.5" />
            </button>
          </div>
        </div>

        <!-- Expanded Detailed Log Entries -->
        <div
          v-if="task.details?.length && expandedTaskIds.has(task.id)"
          class="space-y-2.5 border-t border-slate-200 bg-slate-50/70 p-4 dark:border-white/[0.08] dark:bg-[#0F172A]/60"
        >
          <div
            v-for="entry in task.details"
            :key="entry.id"
            class="rounded-lg border border-slate-200/90 bg-white p-3.5 dark:border-white/[0.08] dark:bg-[#192134]"
          >
            <!-- Entry Top Row: File Name + Primary Source + Score + Time -->
            <div class="flex flex-wrap items-center justify-between gap-2">
              <div class="flex min-w-0 flex-wrap items-center gap-2">
                <CheckCircle2
                  v-if="entry.status === 'succeeded'"
                  class="h-4 w-4 shrink-0 text-emerald-600 dark:text-emerald-400"
                />
                <AlertCircle
                  v-else
                  class="h-4 w-4 shrink-0 text-red-600 dark:text-red-400"
                />
                <span class="truncate text-xs font-semibold text-slate-900 dark:text-white">
                  {{ entry.fileName }}
                </span>

                <!-- Primary Scraper Source Badge -->
                <span
                  v-if="entry.sourceName"
                  class="inline-flex items-center gap-1 rounded-md bg-pink-50 px-2 py-0.5 text-[11px] font-medium text-[#BE185D] ring-1 ring-pink-200/80 dark:bg-[#EC4899]/15 dark:text-pink-200 dark:ring-[#EC4899]/30"
                >
                  <Database class="h-3 w-3" />
                  刮削源：{{ entry.sourceName }}
                  <span v-if="entry.matchScore != null" class="opacity-80">
                    · {{ entry.matchScore }}分
                  </span>
                </span>

                <!-- Lyrics Fallback Source Badge (shown whenever lyrics fetched) -->
                <span
                  v-if="entry.lyricsSourceName"
                  class="inline-flex items-center gap-1 rounded-md bg-blue-50 px-2 py-0.5 text-[11px] font-medium text-blue-700 ring-1 ring-blue-200/80 dark:bg-blue-500/15 dark:text-blue-300 dark:ring-blue-500/30"
                >
                  <Music2 class="h-3 w-3" />
                  歌词源：{{ entry.lyricsSourceName }}
                </span>

                <!-- Organize Mode Badges -->
                <span
                  v-if="entry.organizeMode"
                  class="inline-flex items-center gap-1 rounded-md bg-blue-50 px-2 py-0.5 text-[11px] font-medium text-blue-700 ring-1 ring-blue-200/80 dark:bg-blue-500/15 dark:text-blue-300 dark:ring-blue-500/30"
                >
                  <FolderOutput class="h-3 w-3" />
                  {{ organizeModeLabels[entry.organizeMode] || entry.organizeMode }}
                </span>
                <span
                  v-if="entry.metadataWriteMode"
                  class="rounded-md bg-slate-100 px-2 py-0.5 text-[11px] font-medium text-slate-700 dark:bg-white/[0.08] dark:text-slate-200"
                >
                  {{ writeModeLabels[entry.metadataWriteMode] || entry.metadataWriteMode }}
                </span>
              </div>

              <span class="font-mono-code shrink-0 text-[11px] text-slate-400">
                {{ formatShortTime(entry.timestamp) }}
              </span>
            </div>

            <!-- Note / Error Message -->
            <p
              v-if="entry.message"
              :class="[
                'mt-1.5 text-xs',
                entry.status === 'failed'
                  ? 'text-red-600 dark:text-red-300'
                  : 'text-slate-500 dark:text-slate-400',
              ]"
            >
              {{ entry.message }}
            </p>

            <!-- Tried Scraper Sources Trace -->
            <div v-if="entry.triedSources?.length" class="mt-2.5">
              <p class="mb-1 text-[11px] font-medium text-slate-500 dark:text-slate-400">
                查询刮削源顺序
              </p>
              <div class="flex flex-wrap items-center gap-1.5">
                <span
                  v-for="(attempt, idx) in entry.triedSources"
                  :key="`${attempt.sourceId}-${idx}`"
                  :class="[
                    'inline-flex items-center gap-1 rounded-md px-2 py-0.5 text-[11px]',
                    attempt.error
                      ? 'bg-red-50 text-red-700 ring-1 ring-red-200 dark:bg-red-500/15 dark:text-red-300 dark:ring-red-500/30'
                      : attempt.sourceId === entry.sourceId
                        ? 'bg-emerald-50 font-medium text-emerald-700 ring-1 ring-emerald-200 dark:bg-emerald-500/15 dark:text-emerald-300 dark:ring-emerald-500/30'
                        : 'bg-slate-100 text-slate-600 dark:bg-white/[0.06] dark:text-slate-300',
                  ]"
                  :title="attempt.error || undefined"
                >
                  <span>{{ idx + 1 }}. {{ attempt.sourceName }}</span>
                  <span v-if="attempt.error" class="opacity-80">(报错)</span>
                  <span v-else-if="attempt.hits > 0" class="opacity-80">
                    (命中 {{ attempt.hits }}<template v-if="attempt.topScore != null"> · {{ attempt.topScore }}分</template>)
                  </span>
                  <span v-else class="opacity-70">(无结果)</span>
                </span>
              </div>
            </div>

            <!-- AI Recognition Debug Log -->
            <div
              v-if="entry.aiDebug?.used"
              class="mt-2.5 rounded-lg border border-slate-200/80 bg-slate-50/80 p-2.5 text-xs dark:border-white/[0.08] dark:bg-[#0F172A]/70"
            >
              <div class="flex flex-wrap items-center justify-between gap-2">
                <span class="font-medium text-slate-700 dark:text-slate-200">
                  AI 识别调试日志
                  <span v-if="entry.aiDebug.model" class="font-mono-code ml-1 text-[11px] text-slate-500 dark:text-slate-400">
                    ({{ entry.aiDebug.model }}<template v-if="entry.aiDebug.durationMs != null"> · {{ entry.aiDebug.durationMs }}ms</template>)
                  </span>
                </span>
                <span
                  v-if="entry.aiDebug.error"
                  class="rounded bg-red-100 px-1.5 py-0.5 text-[10px] font-medium text-red-700 dark:bg-red-500/20 dark:text-red-300"
                >
                  AI 报错
                </span>
              </div>
              <p
                v-if="entry.aiDebug.parsedQuery"
                class="mt-1 text-[11px] text-slate-600 dark:text-slate-300"
              >
                提取检索词：{{ entry.aiDebug.parsedQuery.title || '-' }} / {{ entry.aiDebug.parsedQuery.artist || '-' }} / {{ entry.aiDebug.parsedQuery.album || '-' }}
              </p>
              <p
                v-if="entry.aiDebug.error"
                class="mt-1 text-[11px] text-red-600 dark:text-red-300"
              >
                {{ entry.aiDebug.error }}
              </p>
              <pre
                v-if="entry.aiDebug.rawReply"
                class="font-mono-code mt-1.5 max-h-40 overflow-auto rounded bg-white p-2 text-[11px] whitespace-pre-wrap break-all text-slate-700 ring-1 ring-slate-200/80 dark:bg-[#192134] dark:text-slate-300 dark:ring-white/[0.08]"
              >{{ entry.aiDebug.rawReply }}</pre>
            </div>

            <!-- Scraped Fields Grid -->
            <div v-if="entry.fields?.length" class="mt-3">
              <p class="mb-1.5 text-[11px] font-medium text-slate-500 dark:text-slate-400">
                本次刮削字段明细
              </p>
              <div class="grid gap-1.5 sm:grid-cols-2 lg:grid-cols-3">
                <div
                  v-for="f in entry.fields"
                  :key="f.field"
                  class="flex items-start justify-between gap-2 rounded-md border border-slate-200/80 bg-slate-50/80 px-2.5 py-1.5 text-xs dark:border-white/[0.06] dark:bg-[#0F172A]/70"
                >
                  <div class="min-w-0">
                    <span class="text-[11px] text-slate-500 dark:text-slate-400">
                      {{ f.label }}
                    </span>
                    <p
                      class="truncate font-medium text-slate-900 dark:text-slate-100"
                      :title="f.value"
                    >
                      {{ f.value }}
                    </p>
                  </div>
                  <span
                    v-if="f.source"
                    class="shrink-0 rounded bg-white px-1.5 py-0.5 text-[10px] text-slate-500 ring-1 ring-slate-200/80 dark:bg-white/[0.06] dark:text-slate-300 dark:ring-white/[0.08]"
                  >
                    {{ f.source }}
                  </span>
                </div>
              </div>
            </div>

            <!-- Organize Output Details -->
            <div v-if="entry.targetPath || entry.writtenFiles?.length" class="mt-2.5 space-y-1.5">
              <div v-if="entry.targetPath" class="text-xs">
                <span class="text-[11px] text-slate-500 dark:text-slate-400">目标路径：</span>
                <span class="font-mono-code break-all text-slate-800 dark:text-slate-200">
                  {{ entry.targetPath }}
                </span>
              </div>
              <div v-if="entry.writtenFiles?.length" class="flex flex-wrap items-center gap-1.5">
                <span class="text-[11px] text-slate-500 dark:text-slate-400">写入产物：</span>
                <span
                  v-for="wf in entry.writtenFiles"
                  :key="wf"
                  class="inline-flex items-center gap-1 rounded-md bg-emerald-50 px-2 py-0.5 text-[11px] text-emerald-700 ring-1 ring-emerald-200/80 dark:bg-emerald-500/15 dark:text-emerald-300 dark:ring-emerald-500/30"
                >
                  <FileCheck2 class="h-3 w-3" />
                  {{ wf }}
                </span>
              </div>
            </div>
          </div>
        </div>
      </div>
    </div>
  </div>
</template>
