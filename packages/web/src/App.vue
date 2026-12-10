<script setup lang="ts">
import { onMounted, onUnmounted, ref } from 'vue';
import SidebarNav, {
  type NavTab,
  type SettingsSection,
} from './components/SidebarNav.vue';
import ToastContainer from './components/ToastContainer.vue';
import LibraryView from './views/LibraryView.vue';
import SettingsView from './views/SettingsView.vue';
import TasksView from './views/TasksView.vue';
import AboutView from './views/AboutView.vue';
import { useLibraryStore } from './stores/library';
import { useSettingsStore } from './stores/settings';

const VALID_SETTINGS_SECTIONS: SettingsSection[] = [
  'directories',
  'organize',
  'naming',
  'scrapers',
  'automation',
];

function parseRoute(pathname: string): {
  tab: NavTab;
  settingsSection: SettingsSection;
} {
  const normalized = pathname.replace(/\/+$/, '') || '/';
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

function navigateTo(payload: { tab: NavTab; settingsSection?: SettingsSection }) {
  activeTab.value = payload.tab;

  let targetPath = '/';
  if (payload.tab === 'tasks') {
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
  library.selectedTrackId = null;
  navigateTo({ tab: 'library' });
}

function handlePopState() {
  const parsed = parseRoute(window.location.pathname);
  activeTab.value = parsed.tab;
  if (parsed.tab === 'settings') {
    activeSettingsSection.value = parsed.settingsSection;
  }
}

onMounted(async () => {
  window.addEventListener('popstate', handlePopState);
  if (window.location.pathname === '/settings' || window.location.pathname === '/settings/') {
    window.history.replaceState(
      { tab: 'settings', section: activeSettingsSection.value },
      '',
      `/settings/${activeSettingsSection.value}`
    );
  }
  await Promise.all([
    settingsStore.fetchSettings(),
    settingsStore.fetchVersion(),
    settingsStore.fetchEnvironment(),
    library.fetchTracks(),
  ]);
  library.connectEvents();
});

onUnmounted(() => {
  window.removeEventListener('popstate', handlePopState);
});
</script>

<template>
  <div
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
        <TasksView v-else-if="activeTab === 'tasks'" key="tasks" />
        <AboutView v-else-if="activeTab === 'about'" key="about" />
        <SettingsView v-else key="settings" :active-section="activeSettingsSection" />
      </Transition>
    </main>

    <ToastContainer />
  </div>
</template>
