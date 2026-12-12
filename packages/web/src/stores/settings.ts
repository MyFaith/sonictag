import { defineStore } from 'pinia';
import { computed, ref } from 'vue';
import {
  DEFAULT_AI_SETTINGS,
  DEFAULT_AUTOMATION_SETTINGS,
  DEFAULT_ENABLED_SOURCES,
  DEFAULT_PATH_TEMPLATE,
  DEFAULT_SOURCE_PRIORITY,
  type AppSettings,
  type AutomationRuntimeStatus,
  type EnvironmentInfo,
} from '@sonictag/shared';
import { api } from '../api/client';

export const useSettingsStore = defineStore('settings', () => {
  const settings = ref<AppSettings>({
    sourceDir: '',
    targetDir: '',
    organizeMode: 'copy',
    metadataWriteMode: 'embedded',
    hardlinkPtSafe: true,
    hardlinkWriteSidecar: true,
    copyUseReflink: true,
    embedTagsOnCopyMove: true,
    writeLyricsSidecar: true,
    writeCoverSidecar: true,
    pathTemplate: DEFAULT_PATH_TEMPLATE,
    scrapeFields: {
      title: true,
      artist: true,
      albumArtist: true,
      album: true,
      year: true,
      trackNumber: true,
      discNumber: true,
      genre: true,
      cover: true,
      lyrics: true,
    },
    sourcePriority: [...DEFAULT_SOURCE_PRIORITY],
    enabledSources: [...DEFAULT_ENABLED_SOURCES],
    preferSameAlbumSource: true,
    convertTraditionalToSimplified: true,
    discogsToken: '',
    ai: { ...DEFAULT_AI_SETTINGS },
    automation: {
      ...DEFAULT_AUTOMATION_SETTINGS,
      autoScan: { ...DEFAULT_AUTOMATION_SETTINGS.autoScan },
      autoScrape: { ...DEFAULT_AUTOMATION_SETTINGS.autoScrape },
      autoOrganize: { ...DEFAULT_AUTOMATION_SETTINGS.autoOrganize },
    },
  });

  const automationStatus = ref<AutomationRuntimeStatus>({
    enabled: false,
    running: false,
    watching: false,
    watchDir: null,
    lastRunAt: null,
    lastResult: null,
    nextScheduledAt: null,
  });

  const appVersion = ref<string>('1.0.0');
  const environmentInfo = ref<EnvironmentInfo | null>(null);
  const checkingEnvironment = ref(false);
  const loaded = ref(false);
  const saving = ref(false);
  const runningAutomation = ref(false);

  // Defaults to true until initial check resolves to avoid false-disabled flicker
  const hasFfmpeg = computed(() =>
    environmentInfo.value ? environmentInfo.value.capabilities.ffmpeg : true
  );

  async function fetchSettings() {
    const res = await api.getSettings();
    settings.value = res.settings;
    loaded.value = true;
  }

  async function fetchAutomationStatus() {
    try {
      const res = await api.getAutomationStatus();
      automationStatus.value = res.status;
    } catch {
      // ignore transient errors
    }
  }

  async function save(patch?: Partial<AppSettings>) {
    saving.value = true;
    try {
      const res = await api.saveSettings(patch || settings.value);
      settings.value = res.settings;
      if (res.automationStatus) {
        automationStatus.value = res.automationStatus;
      }
      return res.settings;
    } finally {
      saving.value = false;
    }
  }

  async function runAutomationNow() {
    runningAutomation.value = true;
    try {
      const res = await api.runAutomationNow();
      automationStatus.value = res.status;
      return res;
    } finally {
      runningAutomation.value = false;
    }
  }

  async function fetchVersion() {
    try {
      const res = await api.getVersion();
      if (res.version) {
        appVersion.value = res.version;
      }
    } catch {
      // keep default fallback version
    }
  }

  async function fetchEnvironment() {
    checkingEnvironment.value = true;
    try {
      const res = await api.getEnvironment();
      environmentInfo.value = res.environment;
      return res.environment;
    } catch {
      return environmentInfo.value;
    } finally {
      checkingEnvironment.value = false;
    }
  }

  return {
    settings,
    automationStatus,
    appVersion,
    environmentInfo,
    checkingEnvironment,
    hasFfmpeg,
    loaded,
    saving,
    runningAutomation,
    fetchSettings,
    fetchAutomationStatus,
    fetchVersion,
    fetchEnvironment,
    save,
    runAutomationNow,
  };
});
