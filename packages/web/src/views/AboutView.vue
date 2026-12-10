<script setup lang="ts">
import { computed, onMounted } from 'vue';
import {
  Disc3,
  Sparkles,
  ShieldCheck,
  Layers,
  Bot,
  Cpu,
  Terminal,
  RefreshCw,
  Loader2,
  CheckCircle2,
  AlertTriangle,
  XCircle,
} from 'lucide-vue-next';
import { useSettingsStore } from '../stores/settings';

const settingsStore = useSettingsStore();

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
    label: '外部工具已就绪',
  };
});

onMounted(() => {
  if (!settingsStore.environmentInfo) {
    settingsStore.fetchEnvironment();
  }
});
</script>

<template>
  <div class="mx-auto flex h-full min-h-0 w-full max-w-6xl flex-col gap-5">
    <!-- Header -->
    <div class="shrink-0">
      <h2 class="text-xl font-semibold tracking-tight text-slate-900 dark:text-white">
        关于 SonicTag
      </h2>
      <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
        项目介绍、当前版本号与运行环境支持库检测
      </p>
    </div>

    <!-- Scrollable Content -->
    <div class="min-h-0 min-w-0 flex-1 space-y-5 overflow-y-auto pr-1 pb-6">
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

      <!-- Environment & Dependency Check -->
      <section
        class="rounded-2xl border border-slate-200 bg-white p-5 shadow-xs dark:border-white/[0.08] dark:bg-[#192134] dark:shadow-none"
      >
        <div class="flex flex-wrap items-center justify-between gap-3">
          <div class="flex flex-wrap items-center gap-2.5">
            <div class="flex items-center gap-2">
              <Terminal class="h-4 w-4 text-[#DB2777] dark:text-[#EC4899]" />
              <h4 class="text-sm font-semibold text-slate-900 dark:text-white">
                外部依赖环境检测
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

        <div
          v-else-if="settingsStore.environmentInfo"
          class="mt-4 divide-y divide-slate-200/80 overflow-hidden rounded-xl border border-slate-200/80 dark:divide-white/[0.06] dark:border-white/[0.08]"
        >
          <div
            v-for="item in settingsStore.environmentInfo.checks"
            :key="item.id"
            class="space-y-3 bg-slate-50/40 px-4 py-4 dark:bg-[#0F172A]/40"
          >
            <!-- Top Row: Status + Name + Version -->
            <div class="flex flex-col gap-2 sm:flex-row sm:items-start sm:justify-between">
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
                    <span class="text-sm font-semibold text-slate-900 dark:text-white">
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
                      {{ item.required ? '必需' : '可选扩展' }}
                    </span>
                  </div>
                  <p class="mt-0.5 text-xs text-slate-500 dark:text-slate-400">
                    {{ item.description }}
                  </p>
                  <p
                    v-if="item.path"
                    class="font-mono-code mt-1 truncate text-[11px] text-slate-400 dark:text-slate-500"
                    :title="item.path"
                  >
                    路径：{{ item.path }}
                  </p>
                </div>
              </div>

              <div class="flex shrink-0 items-center gap-2 pl-7 sm:pl-0">
                <span
                  v-if="item.version"
                  class="font-mono-code rounded-md border border-emerald-200/80 bg-emerald-50/70 px-2.5 py-0.5 text-[11px] font-medium text-emerald-700 dark:border-emerald-500/30 dark:bg-emerald-500/15 dark:text-emerald-300"
                >
                  v{{ item.version.replace(/^v/i, '') }}
                </span>
                <span
                  v-else
                  class="rounded-md bg-amber-50 px-2.5 py-0.5 text-[11px] font-medium text-amber-700 ring-1 ring-inset ring-amber-200 dark:bg-amber-500/15 dark:text-amber-300 dark:ring-amber-500/30"
                >
                  未安装
                </span>
              </div>
            </div>

            <!-- Feature Mapping & Unavailable Impact -->
            <div class="grid gap-3 pl-7 sm:grid-cols-2">
              <div
                class="rounded-lg border border-slate-200/80 bg-white/80 p-3 dark:border-white/[0.07] dark:bg-[#192134]/70"
              >
                <p class="text-[11px] font-semibold text-slate-700 dark:text-slate-200">
                  对应项目功能
                </p>
                <ul class="mt-1.5 space-y-1">
                  <li
                    v-for="(feat, idx) in item.features"
                    :key="idx"
                    class="flex items-start gap-1.5 text-xs leading-relaxed text-slate-600 dark:text-slate-300"
                  >
                    <span
                      class="mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full bg-emerald-500"
                      aria-hidden="true"
                    />
                    <span>{{ feat }}</span>
                  </li>
                </ul>
              </div>

              <div
                :class="[
                  'rounded-lg border p-3',
                  item.status === 'ok'
                    ? 'border-slate-200/80 bg-white/80 dark:border-white/[0.07] dark:bg-[#192134]/70'
                    : 'border-amber-200 bg-amber-50/70 dark:border-amber-500/30 dark:bg-amber-500/10',
                ]"
              >
                <p
                  :class="[
                    'text-[11px] font-semibold',
                    item.status === 'ok'
                      ? 'text-slate-700 dark:text-slate-200'
                      : 'text-amber-800 dark:text-amber-300',
                  ]"
                >
                  {{ item.status === 'ok' ? '未安装时的功能限制说明' : '当前已置灰不可用的功能' }}
                </p>
                <ul class="mt-1.5 space-y-1">
                  <li
                    v-for="(impact, idx) in item.unavailableImpact"
                    :key="idx"
                    :class="[
                      'flex items-start gap-1.5 text-xs leading-relaxed',
                      item.status === 'ok'
                        ? 'text-slate-500 dark:text-slate-400'
                        : 'text-amber-800 dark:text-amber-200',
                    ]"
                  >
                    <span
                      :class="[
                        'mt-1.5 h-1.5 w-1.5 shrink-0 rounded-full',
                        item.status === 'ok' ? 'bg-slate-400' : 'bg-amber-500',
                      ]"
                      aria-hidden="true"
                    />
                    <span>{{ impact }}</span>
                  </li>
                </ul>
              </div>
            </div>
          </div>
        </div>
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
</template>
