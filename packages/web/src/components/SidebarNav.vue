<script lang="ts">
export type NavTab = 'library' | 'audit' | 'tasks' | 'settings' | 'about';
export type SettingsSection =
  | 'directories'
  | 'organize'
  | 'naming'
  | 'scrapers'
  | 'ai'
  | 'automation'
  | 'security';
</script>

<script setup lang="ts">
import {
  Disc3,
  Library,
  Music2,
  Settings,
  Activity,
  Loader2,
  Menu,
  X,
  Sun,
  Moon,
  Monitor,
  ChevronDown,
  ChevronLeft,
  FolderOpen,
  FolderSync,
  FileText,
  Sparkles,
  ScanSearch,
  Bot,
  Cpu,
  ShieldCheck,
  Info,
} from 'lucide-vue-next';
import { computed, ref, watch } from 'vue';
import { useLibraryStore } from '../stores/library';
import { useSettingsStore } from '../stores/settings';
import { useTheme, type ThemeMode } from '../composables/useTheme';

type NavGroupId = 'workspace' | 'settings';

interface NavChildItem {
  key: string;
  tab: NavTab;
  settingsSection?: SettingsSection;
  label: string;
  icon: typeof Library;
}

interface NavGroup {
  id: NavGroupId;
  label: string;
  icon: typeof Library;
  children: NavChildItem[];
}

const props = defineProps<{
  activeTab: NavTab;
  activeSettingsSection: SettingsSection;
}>();

const emit = defineEmits<{
  (e: 'navigate', payload: { tab: NavTab; settingsSection?: SettingsSection }): void;
  (e: 'go-home'): void;
}>();

const SIDEBAR_COLLAPSED_KEY = 'sonictag_sidebar_collapsed';

const library = useLibraryStore();
const settingsStore = useSettingsStore();
const { theme, setTheme } = useTheme();
const mobileOpen = ref(false);
const collapsed = ref<boolean>(
  typeof window !== 'undefined' &&
    window.localStorage.getItem(SIDEBAR_COLLAPSED_KEY) === '1'
);

// Mobile drawer always shows full expanded layout
const isCollapsed = computed(() => collapsed.value && !mobileOpen.value);

function toggleSidebarCollapse() {
  collapsed.value = !collapsed.value;
  hideTooltip();
  try {
    window.localStorage.setItem(SIDEBAR_COLLAPSED_KEY, collapsed.value ? '1' : '0');
  } catch {
    // ignore storage quota errors
  }
}

const currentThemeOption = computed(
  () => themeOptions.find((o) => o.id === theme.value) ?? themeOptions[0]
);

function cycleTheme() {
  const idx = themeOptions.findIndex((o) => o.id === theme.value);
  const next = themeOptions[(idx + 1) % themeOptions.length];
  setTheme(next.id);
}

// Floating tooltip for collapsed icon mode
interface CollapsedTooltip {
  title: string;
  subtitle?: string;
  badge?: string;
  top: number;
  left: number;
}
const activeTooltip = ref<CollapsedTooltip | null>(null);

function showTooltip(
  ev: MouseEvent | FocusEvent,
  info: { title: string; subtitle?: string; badge?: string }
) {
  if (!isCollapsed.value) return;
  const el = ev.currentTarget as HTMLElement | null;
  if (!el) return;
  const rect = el.getBoundingClientRect();
  activeTooltip.value = {
    ...info,
    top: rect.top + rect.height / 2,
    left: rect.right + 10,
  };
}

function hideTooltip() {
  activeTooltip.value = null;
}

const expandedGroups = ref<Set<NavGroupId>>(new Set(['workspace', 'settings']));

const themeOptions: Array<{
  id: ThemeMode;
  label: string;
  icon: typeof Monitor;
}> = [
  { id: 'auto', label: '跟随系统（自动）', icon: Monitor },
  { id: 'dark', label: '深色模式', icon: Moon },
  { id: 'light', label: '浅色模式', icon: Sun },
];

const navGroups: NavGroup[] = [
  {
    id: 'workspace',
    label: '曲库管理',
    icon: Library,
    children: [
      { key: 'library', tab: 'library', label: '音乐曲库', icon: Music2 },
      { key: 'audit', tab: 'audit', label: 'AI 核对', icon: ScanSearch },
      { key: 'tasks', tab: 'tasks', label: '任务日志', icon: Activity },
    ],
  },
  {
    id: 'settings',
    label: '系统设置',
    icon: Settings,
    children: [
      {
        key: 'settings:directories',
        tab: 'settings',
        settingsSection: 'directories',
        label: '目录配置',
        icon: FolderOpen,
      },
      {
        key: 'settings:organize',
        tab: 'settings',
        settingsSection: 'organize',
        label: '整理与写入',
        icon: FolderSync,
      },
      {
        key: 'settings:naming',
        tab: 'settings',
        settingsSection: 'naming',
        label: '命名格式',
        icon: FileText,
      },
      {
        key: 'settings:scrapers',
        tab: 'settings',
        settingsSection: 'scrapers',
        label: '刮削配置',
        icon: Sparkles,
      },
      {
        key: 'settings:ai',
        tab: 'settings',
        settingsSection: 'ai',
        label: 'AI 配置',
        icon: Cpu,
      },
      {
        key: 'settings:automation',
        tab: 'settings',
        settingsSection: 'automation',
        label: '自动化',
        icon: Bot,
      },
      {
        key: 'settings:security',
        tab: 'settings',
        settingsSection: 'security',
        label: '安全设置',
        icon: ShieldCheck,
      },
    ],
  },
];

function isChildActive(item: NavChildItem): boolean {
  if (item.tab !== props.activeTab) return false;
  if (item.tab === 'settings') {
    return item.settingsSection === props.activeSettingsSection;
  }
  return true;
}

function isGroupActive(group: NavGroup): boolean {
  return group.children.some((child) => isChildActive(child));
}

function isGroupExpanded(id: NavGroupId): boolean {
  return expandedGroups.value.has(id);
}

function toggleGroup(id: NavGroupId) {
  const next = new Set(expandedGroups.value);
  if (next.has(id)) {
    next.delete(id);
  } else {
    next.add(id);
  }
  expandedGroups.value = next;
}

// Automatically expand the parent group when active route changes externally
watch(
  () => props.activeTab,
  (tab) => {
    if (tab === 'about') return;
    const groupId: NavGroupId = tab === 'settings' ? 'settings' : 'workspace';
    if (!expandedGroups.value.has(groupId)) {
      const next = new Set(expandedGroups.value);
      next.add(groupId);
      expandedGroups.value = next;
    }
  }
);

function selectChild(item: NavChildItem) {
  emit('navigate', {
    tab: item.tab,
    settingsSection: item.settingsSection,
  });
  mobileOpen.value = false;
}

function handleGoHome() {
  emit('go-home');
  mobileOpen.value = false;
}
</script>

<template>
  <!-- Mobile Top Header -->
  <header
    class="flex items-center justify-between border-b border-slate-200 bg-white/95 px-4 py-3 backdrop-blur dark:border-white/[0.08] dark:bg-[#0F172A]/95 lg:hidden"
  >
    <button
      type="button"
      title="回到首页"
      class="flex cursor-pointer items-center gap-2.5 rounded-lg text-left transition-opacity hover:opacity-85"
      @click="handleGoHome"
    >
      <div
        class="flex h-8 w-8 items-center justify-center rounded-lg bg-[#EC4899]/15 text-[#DB2777] ring-1 ring-[#EC4899]/30 dark:text-[#EC4899]"
      >
        <Disc3 class="h-4.5 w-4.5" />
      </div>
      <span class="text-base font-semibold tracking-tight text-slate-900 dark:text-white">
        SonicTag
      </span>
      <span
        class="font-mono-code rounded-md bg-slate-100 px-1.5 py-0.5 text-[10px] font-medium text-slate-500 ring-1 ring-inset ring-slate-200/80 dark:bg-white/[0.06] dark:text-slate-400 dark:ring-white/[0.08]"
      >
        v{{ settingsStore.appVersion }}
      </span>
    </button>

    <div class="flex items-center gap-1.5">
      <div
        role="radiogroup"
        aria-label="外观主题"
        class="inline-flex items-center rounded-lg border border-slate-200 bg-slate-100 p-0.5 dark:border-white/[0.08] dark:bg-[#192134]"
      >
        <button
          v-for="opt in themeOptions"
          :key="opt.id"
          type="button"
          role="radio"
          :aria-checked="theme === opt.id"
          :aria-label="opt.label"
          :title="opt.label"
          :class="[
            'flex h-7 w-7 cursor-pointer items-center justify-center rounded-md transition-all duration-150',
            theme === opt.id
              ? 'bg-white text-[#DB2777] shadow-xs dark:bg-[#0F172A] dark:text-[#EC4899]'
              : 'text-slate-500 hover:text-slate-900 dark:text-slate-400 dark:hover:text-white',
          ]"
          @click="setTheme(opt.id)"
        >
          <component :is="opt.icon" class="h-3.5 w-3.5" aria-hidden="true" />
        </button>
      </div>
      <button
        type="button"
        aria-label="切换导航菜单"
        class="flex h-10 w-10 cursor-pointer items-center justify-center rounded-lg text-slate-600 transition-colors hover:bg-slate-100 hover:text-slate-900 dark:text-slate-300 dark:hover:bg-white/[0.06] dark:hover:text-white"
        @click="mobileOpen = !mobileOpen"
      >
        <X v-if="mobileOpen" class="h-5 w-5" />
        <Menu v-else class="h-5 w-5" />
      </button>
    </div>
  </header>

  <!-- Sidebar -->
  <aside
    :class="[
      'fixed inset-y-0 left-0 z-40 flex h-screen shrink-0 flex-col border-r border-slate-200 bg-white transition-[width,transform] duration-300 ease-[cubic-bezier(0.22,1,0.36,1)] dark:border-white/[0.08] dark:bg-[#0B1120] lg:sticky lg:top-0 lg:translate-x-0',
      mobileOpen ? 'w-60 translate-x-0' : '-translate-x-full',
      isCollapsed ? 'lg:w-[72px]' : 'lg:w-60',
    ]"
  >
    <!-- Desktop Collapse/Expand Edge Toggle -->
    <button
      type="button"
      :aria-label="isCollapsed ? '展开侧边栏' : '收起侧边栏'"
      :title="isCollapsed ? '展开侧边栏' : '收起侧边栏'"
      class="interactive-press absolute top-6 -right-3 z-50 hidden h-6 w-6 cursor-pointer items-center justify-center rounded-full border border-slate-200 bg-white text-slate-500 shadow-sm transition-colors hover:border-[#DB2777]/50 hover:text-[#DB2777] dark:border-white/[0.12] dark:bg-[#192134] dark:text-slate-400 dark:hover:border-[#EC4899]/50 dark:hover:text-[#EC4899] lg:flex"
      @click="toggleSidebarCollapse"
    >
      <ChevronLeft
        :class="[
          'h-3.5 w-3.5 transition-transform duration-300 ease-[cubic-bezier(0.34,1.56,0.64,1)]',
          isCollapsed ? 'rotate-180' : 'rotate-0',
        ]"
        aria-hidden="true"
      />
    </button>

    <!-- Clickable Top-Left Brand (Go Home) -->
    <div
      :class="[
        'border-b border-slate-200 py-4 transition-[padding] duration-300 ease-[cubic-bezier(0.22,1,0.36,1)] dark:border-white/[0.08]',
        isCollapsed ? 'px-3' : 'px-4',
      ]"
    >
      <button
        type="button"
        :title="isCollapsed ? undefined : '点击回到首页'"
        :class="[
          'flex w-full cursor-pointer items-center rounded-xl py-1 text-left transition-colors hover:bg-slate-100 dark:hover:bg-white/[0.05]',
          isCollapsed ? 'justify-center px-0' : 'gap-3 px-1.5',
        ]"
        @click="handleGoHome"
        @mouseenter="
          showTooltip($event, {
            title: 'SonicTag',
            subtitle: '点击回到首页',
            badge: `v${settingsStore.appVersion}`,
          })
        "
        @mouseleave="hideTooltip"
        @focus="
          showTooltip($event, {
            title: 'SonicTag',
            subtitle: '点击回到首页',
            badge: `v${settingsStore.appVersion}`,
          })
        "
        @blur="hideTooltip"
      >
        <div
          class="flex h-9 w-9 shrink-0 items-center justify-center rounded-xl bg-gradient-to-br from-[#EC4899] to-[#DB2777] text-white shadow-lg shadow-[#EC4899]/20"
        >
          <Disc3 class="h-5 w-5" />
        </div>
        <div v-if="!isCollapsed" class="min-w-0 overflow-hidden">
          <div class="flex items-center gap-1.5">
            <h1 class="truncate text-base font-semibold tracking-tight text-slate-900 dark:text-white">
              SonicTag
            </h1>
            <span
              class="font-mono-code shrink-0 rounded-md bg-slate-100 px-1.5 py-0.5 text-[10px] leading-none font-medium text-slate-500 ring-1 ring-inset ring-slate-200/80 dark:bg-white/[0.06] dark:text-slate-400 dark:ring-white/[0.08]"
            >
              v{{ settingsStore.appVersion }}
            </span>
          </div>
          <p class="truncate text-xs text-slate-500 dark:text-slate-400">
            音乐刮削与整理中心
          </p>
        </div>
      </button>
    </div>

    <!-- Navigation: Expanded Two-Level Tree vs. Collapsed Icon Rail -->
    <nav
      :class="[
        'flex-1 overflow-y-auto transition-[padding] duration-300 ease-[cubic-bezier(0.22,1,0.36,1)]',
        isCollapsed ? 'space-y-2 p-2.5' : 'space-y-3 p-3',
      ]"
      aria-label="主导航"
      @scroll="hideTooltip"
    >
      <!-- Collapsed Icon Rail Mode -->
      <template v-if="isCollapsed">
        <div
          v-for="(group, gIdx) in navGroups"
          :key="group.id"
          :class="gIdx > 0 ? 'border-t border-slate-200 pt-2 dark:border-white/[0.08]' : ''"
        >
          <div class="space-y-1">
            <button
              v-for="child in group.children"
              :key="child.key"
              type="button"
              :aria-label="`${group.label} · ${child.label}`"
              :aria-current="isChildActive(child) ? 'page' : undefined"
              :class="[
                'interactive-press relative mx-auto flex h-10 w-10 cursor-pointer items-center justify-center rounded-xl transition-colors duration-150',
                isChildActive(child)
                  ? 'bg-[#EC4899]/12 text-[#DB2777] ring-1 ring-inset ring-[#EC4899]/30 dark:bg-[#EC4899]/15 dark:text-[#EC4899] dark:ring-[#EC4899]/35'
                  : 'text-slate-500 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-white/[0.06] dark:hover:text-white',
              ]"
              @click="selectChild(child)"
              @mouseenter="
                showTooltip($event, {
                  title: child.label,
                  subtitle: group.label,
                  badge:
                    child.key === 'library' && library.stats.total > 0
                      ? `${library.stats.total} 首`
                      : child.key === 'tasks' && library.activeTasks.length > 0
                        ? '运行中'
                        : child.key === 'settings:automation' &&
                            settingsStore.settings.automation?.enabled
                          ? '已开启'
                          : undefined,
                })
              "
              @mouseleave="hideTooltip"
              @focus="
                showTooltip($event, {
                  title: child.label,
                  subtitle: group.label,
                })
              "
              @blur="hideTooltip"
            >
              <component :is="child.icon" class="h-4.5 w-4.5 shrink-0" aria-hidden="true" />

              <!-- Collapsed corner status indicators -->
              <Loader2
                v-if="child.key === 'tasks' && library.activeTasks.length > 0"
                class="absolute top-1.5 right-1.5 h-2.5 w-2.5 animate-spin text-[#DB2777] dark:text-[#EC4899]"
                aria-label="有任务正在运行"
              />
              <span
                v-else-if="
                  child.key === 'settings:automation' &&
                  settingsStore.settings.automation?.enabled
                "
                class="absolute top-1.5 right-1.5 h-2 w-2 rounded-full bg-emerald-500 ring-2 ring-white dark:ring-[#0B1120]"
              />
            </button>
          </div>
        </div>

        <!-- Level 1 Standalone Item #3: About (Collapsed) -->
        <div class="border-t border-slate-200 pt-2 dark:border-white/[0.08]">
          <button
            type="button"
            aria-label="关于"
            :aria-current="activeTab === 'about' ? 'page' : undefined"
            :class="[
              'interactive-press relative mx-auto flex h-10 w-10 cursor-pointer items-center justify-center rounded-xl transition-colors duration-150',
              activeTab === 'about'
                ? 'bg-[#EC4899]/12 text-[#DB2777] ring-1 ring-inset ring-[#EC4899]/30 dark:bg-[#EC4899]/15 dark:text-[#EC4899] dark:ring-[#EC4899]/35'
                : 'text-slate-500 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-white/[0.06] dark:hover:text-white',
            ]"
            @click="selectChild({ key: 'about', tab: 'about', label: '关于', icon: Info })"
            @mouseenter="
              showTooltip($event, {
                title: '关于',
                subtitle: '项目信息与环境检测',
                badge: `v${settingsStore.appVersion}`,
              })
            "
            @mouseleave="hideTooltip"
            @focus="
              showTooltip($event, {
                title: '关于',
                subtitle: '项目信息与环境检测',
                badge: `v${settingsStore.appVersion}`,
              })
            "
            @blur="hideTooltip"
          >
            <Info class="h-4.5 w-4.5 shrink-0" aria-hidden="true" />
          </button>
        </div>
      </template>

      <!-- Expanded Two-Level Hierarchical Navigation -->
      <template v-else>
        <div v-for="group in navGroups" :key="group.id">
          <!-- Level 1: Parent Group Button -->
          <button
            type="button"
            :aria-expanded="isGroupExpanded(group.id)"
            :class="[
              'flex w-full cursor-pointer items-center justify-between rounded-lg px-2.5 py-2 text-[13px] font-semibold transition-colors duration-150',
              isGroupActive(group) && !isGroupExpanded(group.id)
                ? 'bg-slate-100 text-slate-900 dark:bg-white/[0.06] dark:text-white'
                : isGroupActive(group)
                  ? 'text-slate-900 hover:bg-slate-100/80 dark:text-white dark:hover:bg-white/[0.04]'
                  : 'text-slate-600 hover:bg-slate-100/80 hover:text-slate-900 dark:text-slate-300 dark:hover:bg-white/[0.04] dark:hover:text-white',
            ]"
            @click="toggleGroup(group.id)"
          >
            <span class="flex items-center gap-2.5">
              <component
                :is="group.icon"
                :class="[
                  'h-4 w-4 shrink-0 transition-colors',
                  isGroupActive(group)
                    ? 'text-[#DB2777] dark:text-[#EC4899]'
                    : 'text-slate-400 dark:text-slate-500',
                ]"
                aria-hidden="true"
              />
              <span class="truncate">{{ group.label }}</span>
            </span>

            <span class="flex items-center gap-1.5">
              <!-- Collapsed group status hints -->
              <Loader2
                v-if="
                  group.id === 'workspace' &&
                  !isGroupExpanded(group.id) &&
                  library.activeTasks.length > 0
                "
                class="h-3.5 w-3.5 animate-spin text-[#DB2777] dark:text-[#EC4899]"
                aria-label="有任务正在运行"
              />
              <span
                v-else-if="
                  group.id === 'settings' &&
                  !isGroupExpanded(group.id) &&
                  settingsStore.settings.automation?.enabled
                "
                title="自动化已开启"
                class="h-2 w-2 rounded-full bg-emerald-500"
              />
              <ChevronDown
                :class="[
                  'h-3.5 w-3.5 text-slate-400 transition-transform duration-300 ease-[cubic-bezier(0.34,1.56,0.64,1)] dark:text-slate-500',
                  isGroupExpanded(group.id) ? 'rotate-0' : '-rotate-90',
                ]"
                aria-hidden="true"
              />
            </span>
          </button>

          <!-- Level 2: Smooth Non-linear Accordion with Tree Guide Line -->
          <div :class="['accordion-grid', isGroupExpanded(group.id) ? 'is-open' : '']">
            <div class="accordion-inner">
              <div
                class="relative ml-[17px] mt-1 space-y-0.5 border-l border-slate-200 pl-3 dark:border-white/[0.08]"
              >
                <button
                  v-for="child in group.children"
                  :key="child.key"
                  type="button"
                  :aria-current="isChildActive(child) ? 'page' : undefined"
                  :class="[
                    'interactive-press relative flex w-full cursor-pointer items-center justify-between rounded-lg px-2.5 py-2 text-[13px] font-medium transition-colors duration-150',
                    isChildActive(child)
                      ? 'bg-[#EC4899]/10 text-[#BE185D] ring-1 ring-inset ring-[#EC4899]/25 dark:bg-[#EC4899]/15 dark:text-[#F472B6] dark:ring-[#EC4899]/30'
                      : 'text-slate-600 hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-white/[0.05] dark:hover:text-white',
                  ]"
                  @click="selectChild(child)"
                >
                  <!-- Active indicator bar on the tree guide line -->
                  <span
                    v-if="isChildActive(child)"
                    aria-hidden="true"
                    class="absolute top-1.5 bottom-1.5 -left-[13px] w-0.5 rounded-full bg-[#DB2777] dark:bg-[#EC4899]"
                  />

                  <span class="flex min-w-0 items-center gap-2">
                    <component
                      :is="child.icon"
                      :class="[
                        'h-3.5 w-3.5 shrink-0',
                        isChildActive(child)
                          ? 'text-[#DB2777] dark:text-[#EC4899]'
                          : 'text-slate-400 dark:text-slate-500',
                      ]"
                      aria-hidden="true"
                    />
                    <span class="truncate">{{ child.label }}</span>
                  </span>

                  <!-- Library track count badge -->
                  <span
                    v-if="child.key === 'library' && library.stats.total > 0"
                    :class="[
                      'rounded-full px-1.5 py-0.5 text-[11px] leading-none font-medium tabular-nums transition-colors',
                      isChildActive(child)
                        ? 'bg-[#DB2777] text-white dark:bg-[#EC4899] dark:text-black'
                        : 'bg-[#DB2777]/12 text-[#BE185D] dark:bg-[#EC4899]/20 dark:text-[#F472B6]',
                    ]"
                  >
                    {{ library.stats.total }}
                  </span>

                  <!-- Tasks running spinner -->
                  <Loader2
                    v-else-if="child.key === 'tasks' && library.activeTasks.length > 0"
                    class="h-3.5 w-3.5 shrink-0 animate-spin text-[#DB2777] dark:text-[#EC4899]"
                    aria-label="有任务正在运行"
                  />

                  <!-- Automation active dot -->
                  <span
                    v-else-if="
                      child.key === 'settings:automation' &&
                      settingsStore.settings.automation?.enabled
                    "
                    title="自动化运行中"
                    class="h-2 w-2 shrink-0 rounded-full bg-emerald-500"
                  />
                </button>
              </div>
            </div>
          </div>
        </div>

        <!-- Level 1 Standalone Item #3: About (Expanded) -->
        <div>
          <button
            type="button"
            :aria-current="activeTab === 'about' ? 'page' : undefined"
            :class="[
              'interactive-press flex w-full cursor-pointer items-center justify-between rounded-lg px-2.5 py-2 text-[13px] font-semibold transition-colors duration-150',
              activeTab === 'about'
                ? 'bg-[#EC4899]/10 text-[#BE185D] ring-1 ring-inset ring-[#EC4899]/25 dark:bg-[#EC4899]/15 dark:text-[#F472B6] dark:ring-[#EC4899]/30'
                : 'text-slate-600 hover:bg-slate-100/80 hover:text-slate-900 dark:text-slate-300 dark:hover:bg-white/[0.04] dark:hover:text-white',
            ]"
            @click="selectChild({ key: 'about', tab: 'about', label: '关于', icon: Info })"
          >
            <span class="flex items-center gap-2.5">
              <Info
                :class="[
                  'h-4 w-4 shrink-0 transition-colors',
                  activeTab === 'about'
                    ? 'text-[#DB2777] dark:text-[#EC4899]'
                    : 'text-slate-400 dark:text-slate-500',
                ]"
                aria-hidden="true"
              />
              <span class="truncate">关于</span>
            </span>
          </button>
        </div>
      </template>
    </nav>

    <!-- Bottom Theme Switcher -->
    <div
      :class="[
        'border-t border-slate-200 transition-[padding] duration-300 ease-[cubic-bezier(0.22,1,0.36,1)] dark:border-white/[0.08]',
        isCollapsed ? 'p-2.5' : 'p-3',
      ]"
    >
      <!-- Collapsed Theme Cycle Button -->
      <button
        v-if="isCollapsed"
        type="button"
        :aria-label="`切换主题（当前：${currentThemeOption.label}）`"
        class="interactive-press mx-auto flex h-10 w-10 cursor-pointer items-center justify-center rounded-xl border border-slate-200 bg-slate-100 text-[#DB2777] transition-colors hover:bg-slate-200/70 dark:border-white/[0.08] dark:bg-[#192134] dark:text-[#EC4899] dark:hover:bg-[#1E2940]"
        @click="cycleTheme"
        @mouseenter="
          showTooltip($event, {
            title: currentThemeOption.label,
            subtitle: '点击切换外观主题',
          })
        "
        @mouseleave="hideTooltip"
        @focus="
          showTooltip($event, {
            title: currentThemeOption.label,
            subtitle: '点击切换外观主题',
          })
        "
        @blur="hideTooltip"
      >
        <component :is="currentThemeOption.icon" class="h-4 w-4" aria-hidden="true" />
      </button>

      <!-- Expanded 3-Way Theme Radio Group -->
      <div
        v-else
        role="radiogroup"
        aria-label="外观主题"
        class="grid grid-cols-3 gap-1 rounded-xl border border-slate-200 bg-slate-100 p-1 dark:border-white/[0.08] dark:bg-[#192134]"
      >
        <button
          v-for="opt in themeOptions"
          :key="opt.id"
          type="button"
          role="radio"
          :aria-checked="theme === opt.id"
          :aria-label="opt.label"
          :title="opt.label"
          :class="[
            'interactive-press flex h-8 cursor-pointer items-center justify-center rounded-lg transition-all duration-150',
            theme === opt.id
              ? 'bg-white text-[#DB2777] shadow-xs dark:bg-[#0F172A] dark:text-[#EC4899]'
              : 'text-slate-500 hover:text-slate-900 dark:text-slate-400 dark:hover:text-white',
          ]"
          @click="setTheme(opt.id)"
        >
          <component :is="opt.icon" class="h-4 w-4" aria-hidden="true" />
        </button>
      </div>
    </div>
  </aside>

  <!-- Collapsed Mode Floating Tooltip -->
  <Teleport to="body">
    <div
      v-if="isCollapsed"
      :style="
        activeTooltip
          ? { top: `${activeTooltip.top}px`, left: `${activeTooltip.left}px` }
          : undefined
      "
      class="pointer-events-none fixed z-[80] -translate-y-1/2"
    >
      <Transition name="pop-confirm">
        <div
          v-if="activeTooltip"
          role="tooltip"
          class="origin-left rounded-lg border border-slate-200/90 bg-white/95 px-2.5 py-1.5 text-xs shadow-lg ring-1 ring-black/[0.04] backdrop-blur dark:border-white/[0.12] dark:bg-[#192134]/95 dark:shadow-black/50 dark:ring-white/[0.05]"
        >
          <div class="flex items-center gap-2 whitespace-nowrap">
            <div>
              <p
                v-if="activeTooltip.subtitle"
                class="text-[10px] leading-tight text-slate-400 dark:text-slate-500"
              >
                {{ activeTooltip.subtitle }}
              </p>
              <p class="font-medium text-slate-900 dark:text-white">
                {{ activeTooltip.title }}
              </p>
            </div>
            <span
              v-if="activeTooltip.badge"
              class="rounded-full bg-[#DB2777]/12 px-1.5 py-0.5 text-[10px] font-medium text-[#BE185D] dark:bg-[#EC4899]/20 dark:text-[#F472B6]"
            >
              {{ activeTooltip.badge }}
            </span>
          </div>
        </div>
      </Transition>
    </div>
  </Teleport>

  <!-- Mobile backdrop -->
  <div
    v-if="mobileOpen"
    class="fixed inset-0 z-30 bg-black/50 backdrop-blur-xs lg:hidden"
    @click="mobileOpen = false"
  />
</template>
