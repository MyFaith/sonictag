<script setup lang="ts">
import { onMounted, onUnmounted, ref, watch } from 'vue';
import SidebarNav, {
  type NavTab,
  type SettingsSection,
} from './components/SidebarNav.vue';
import ToastContainer from './components/ToastContainer.vue';
import LibraryView from './views/LibraryView.vue';
import AuditView from './views/AuditView.vue';
import SettingsView from './views/SettingsView.vue';
import TasksView from './views/TasksView.vue';
import AboutView from './views/AboutView.vue';
import AuthView from './views/AuthView.vue';
import { useLibraryStore } from './stores/library';
import { useSettingsStore } from './stores/settings';
import { useAuthStore } from './stores/auth';

const VALID_SETTINGS_SECTIONS: SettingsSection[] = [
  'directories',
  'organize',
  'naming',
  'scrapers',
  'ai',
  'automation',
  'security',
];

function parseRoute(pathname: string): {
  tab: NavTab;
  settingsSection: SettingsSection;
} {
  const normalized = pathname.replace(/\/+$/, '') || '/';
  if (normalized === '/audit') {
    return { tab: 'audit', settingsSection: 'directories' };
  }
  if (normalized === '/tasks') {
    return { tab: 'tasks', settingsSection: 'directories' };
  }
  if (normalized === '/about') {
    return { tab: 'about', settingsSection: 'directories' };
  }
  if (normalized === '/settings' || normalized.startsWith('/settings/')) {
    const sub = normalized.split('/')[2] as SettingsSection | undefined;
    const section =
      sub && VALID_SETTINGS_SECTIONS.includes(sub) ? sub : 'directories';
    return { tab: 'settings', settingsSection: section };
  }
  return { tab: 'library', settingsSection: 'directories' };
}

const initialRoute = parseRoute(window.location.pathname);
const activeTab = ref<NavTab>(initialRoute.tab);
const activeSettingsSection = ref<SettingsSection>(initialRoute.settingsSection);

const library = useLibraryStore();
const settingsStore = useSettingsStore();
const auth = useAuthStore();
const appBootstrapped = ref(false);

async function bootstrapWorkspace() {
  if (appBootstrapped.value) return;
  appBootstrapped.value = true;
  await Promise.all([
    settingsStore.fetchSettings(),
    settingsStore.fetchEnvironment(),
    library.fetchTracks(),
  ]);
  library.connectEvents();
}

function syncAuthUrl() {
  if (!auth.checked) return;
  if (auth.needsPasswordSetup) {
    if (window.location.pathname !== '/setup-password') {
      window.history.replaceState({}, '', '/setup-password');
    }
    return;
  }
  if (!auth.authenticated) {
    if (window.location.pathname !== '/login') {
      window.history.replaceState({}, '', '/login');
    }
  }
}

function navigateTo(payload: { tab: NavTab; settingsSection?: SettingsSection }) {
  // Strictly block navigation when password setup is required or not authenticated
  if (auth.needsPasswordSetup || !auth.authenticated) {
    syncAuthUrl();
    return;
  }

  activeTab.value = payload.tab;

  let targetPath = '/';
  if (payload.tab === 'audit') {
    targetPath = '/audit';
  } else if (payload.tab === 'tasks') {
    targetPath = '/tasks';
  } else if (payload.tab === 'about') {
    targetPath = '/about';
  } else if (payload.tab === 'settings') {
    const section = payload.settingsSection ?? activeSettingsSection.value;
    activeSettingsSection.value = section;
    targetPath = `/settings/${section}`;
  }

  if (window.location.pathname !== targetPath) {
    window.history.pushState(
      { tab: activeTab.value, section: activeSettingsSection.value },
      '',
      targetPath
    );
  }
}

function goHome() {
  if (auth.needsPasswordSetup || !auth.authenticated) {
    syncAuthUrl();
    return;
  }
  library.selectedTrackId = null;
  navigateTo({ tab: 'library' });
}

function handlePopState() {
  if (auth.needsPasswordSetup || !auth.authenticated) {
    syncAuthUrl();
    return;
  }
  const parsed = parseRoute(window.location.pathname);
  activeTab.value = parsed.tab;
  if (parsed.tab === 'settings') {
    activeSettingsSection.value = parsed.settingsSection;
  }
}

async function handleAuthenticated() {
  // Restore landing route after login / initial password setup
  const target =
    window.location.pathname === '/login' || window.location.pathname === '/setup-password'
      ? '/'
      : window.location.pathname;
  const parsed = parseRoute(target);
  activeTab.value = parsed.tab;
  if (parsed.tab === 'settings') {
    activeSettingsSection.value = parsed.settingsSection;
  }
  window.history.replaceState(
    { tab: activeTab.value, section: activeSettingsSection.value },
    '',
    parsed.tab === 'settings'
      ? `/settings/${activeSettingsSection.value}`
      : parsed.tab === 'audit'
        ? '/audit'
        : parsed.tab === 'tasks'
          ? '/tasks'
          : parsed.tab === 'about'
            ? '/about'
            : '/'
  );
  await bootstrapWorkspace();
}

watch(
  () => [auth.checked, auth.needsPasswordSetup, auth.authenticated] as const,
  ([checked, needsSetup, authenticated]) => {
    if (!checked) return;
    if (needsSetup || !authenticated) {
      appBootstrapped.value = false;
      syncAuthUrl();
    }
  }
);

onMounted(async () => {
  window.addEventListener('popstate', handlePopState);
  await Promise.all([auth.fetchStatus(), settingsStore.fetchVersion()]);

  if (auth.needsPasswordSetup || !auth.authenticated) {
    syncAuthUrl();
    return;
  }

  if (window.location.pathname === '/settings' || window.location.pathname === '/settings/') {
    window.history.replaceState(
      { tab: 'settings', section: activeSettingsSection.value },
      '',
      `/settings/${activeSettingsSection.value}`
    );
  }
  await bootstrapWorkspace();
});

onUnmounted(() => {
  window.removeEventListener('popstate', handlePopState);
});
</script>

<template>
  <!-- Initial Auth Check Loading State -->
  <div
    v-if="!auth.checked"
    class="flex h-screen items-center justify-center bg-slate-50 text-slate-500 dark:bg-[#0B1120] dark:text-slate-400"
  >
    <span class="text-xs">正在加载...</span>
  </div>

  <!-- Mandatory First-Time Password Setup or Login Gate -->
  <AuthView
    v-else-if="auth.needsPasswordSetup || !auth.authenticated"
    @authenticated="handleAuthenticated"
  />

  <!-- Main Authenticated Application -->
  <div
    v-else
    class="flex h-screen flex-col overflow-hidden bg-slate-50 text-slate-900 transition-colors duration-200 dark:bg-[#0F172A] dark:text-white lg:flex-row"
  >
    <SidebarNav
      :active-tab="activeTab"
      :active-settings-section="activeSettingsSection"
      @navigate="navigateTo"
      @go-home="goHome"
    />

    <main class="flex min-h-0 min-w-0 flex-1 flex-col overflow-hidden p-5 sm:p-6">
      <Transition name="page-switch" mode="out-in">
        <LibraryView
          v-if="activeTab === 'library'"
          key="library"
          @open-settings="navigateTo({ tab: 'settings', settingsSection: 'directories' })"
        />
        <AuditView
          v-else-if="activeTab === 'audit'"
          key="audit"
          @open-ai-settings="navigateTo({ tab: 'settings', settingsSection: 'ai' })"
        />
        <TasksView v-else-if="activeTab === 'tasks'" key="tasks" />
        <AboutView v-else-if="activeTab === 'about'" key="about" />
        <SettingsView v-else key="settings" :active-section="activeSettingsSection" />
      </Transition>
    </main>

    <ToastContainer />
  </div>
</template>
