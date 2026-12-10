import { defineStore } from 'pinia';
import { ref } from 'vue';
import type { AuthStatus } from '@sonictag/shared';
import { api, setUnauthorizedHandler } from '../api/client';

export const useAuthStore = defineStore('auth', () => {
  const checked = ref(false);
  const needsPasswordSetup = ref(false);
  const authenticated = ref(false);
  const passwordUpdatedAt = ref<string | null>(null);
  const submitting = ref(false);

  function applyStatus(status: AuthStatus) {
    needsPasswordSetup.value = status.needsPasswordSetup;
    authenticated.value = status.authenticated;
    passwordUpdatedAt.value = status.passwordUpdatedAt;
    checked.value = true;
  }

  setUnauthorizedHandler((code) => {
    authenticated.value = false;
    if (code === 'PASSWORD_SETUP_REQUIRED') {
      needsPasswordSetup.value = true;
    }
  });

  async function fetchStatus() {
    try {
      const status = await api.getAuthStatus();
      applyStatus(status);
      return status;
    } catch {
      checked.value = true;
      authenticated.value = false;
      return null;
    }
  }

  async function setupPassword(password: string) {
    submitting.value = true;
    try {
      const status = await api.setupPassword(password);
      applyStatus(status);
      return status;
    } finally {
      submitting.value = false;
    }
  }

  async function login(password: string) {
    submitting.value = true;
    try {
      const status = await api.login(password);
      applyStatus(status);
      return status;
    } finally {
      submitting.value = false;
    }
  }

  async function changePassword(currentPassword: string, newPassword: string) {
    submitting.value = true;
    try {
      const status = await api.changePassword(currentPassword, newPassword);
      applyStatus(status);
      return status;
    } finally {
      submitting.value = false;
    }
  }

  async function logout() {
    submitting.value = true;
    try {
      const status = await api.logout();
      applyStatus(status);
    } finally {
      submitting.value = false;
    }
  }

  return {
    checked,
    needsPasswordSetup,
    authenticated,
    passwordUpdatedAt,
    submitting,
    fetchStatus,
    setupPassword,
    login,
    changePassword,
    logout,
  };
});
