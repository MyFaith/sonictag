<script setup lang="ts">
import { computed, ref, watch } from 'vue';
import {
  Disc3,
  Lock,
  ShieldAlert,
  Eye,
  EyeOff,
  ArrowRight,
  Loader2,
  AlertCircle,
} from 'lucide-vue-next';
import { useAuthStore } from '../stores/auth';
import { useSettingsStore } from '../stores/settings';

const emit = defineEmits<{
  (e: 'authenticated'): void;
}>();

const auth = useAuthStore();
const settingsStore = useSettingsStore();

const password = ref('');
const confirmPassword = ref('');
const showPassword = ref(false);
const showConfirm = ref(false);
const errorMessage = ref('');

const isSetupMode = computed(() => auth.needsPasswordSetup);

watch(isSetupMode, () => {
  password.value = '';
  confirmPassword.value = '';
  errorMessage.value = '';
});

async function handleSubmit() {
  errorMessage.value = '';

  if (!password.value) {
    errorMessage.value = isSetupMode.value ? '请输入要设置的访问密码' : '请输入访问密码';
    return;
  }

  if (isSetupMode.value) {
    if (password.value.length < 6) {
      errorMessage.value = '密码长度至少需要 6 位';
      return;
    }
    if (password.value !== confirmPassword.value) {
      errorMessage.value = '两次输入的密码不一致，请重新确认';
      return;
    }
    try {
      await auth.setupPassword(password.value);
      password.value = '';
      confirmPassword.value = '';
      emit('authenticated');
    } catch (err) {
      errorMessage.value = err instanceof Error ? err.message : '设置密码失败，请重试';
    }
  } else {
    try {
      await auth.login(password.value);
      password.value = '';
      emit('authenticated');
    } catch (err) {
      errorMessage.value = err instanceof Error ? err.message : '登录失败，请检查密码';
    }
  }
}
</script>

<template>
  <div
    class="relative flex min-h-screen w-full items-center justify-center overflow-hidden bg-slate-50 px-4 py-10 dark:bg-[#0B1120]"
  >
    <!-- Soft Ambient Glow -->
    <div
      aria-hidden="true"
      class="pointer-events-none absolute -top-32 left-1/2 h-80 w-80 -translate-x-1/2 rounded-full bg-[#EC4899]/15 blur-3xl dark:bg-[#EC4899]/12"
    />

    <div
      class="relative w-full max-w-md rounded-2xl border border-slate-200 bg-white/95 p-7 shadow-xl backdrop-blur dark:border-white/[0.1] dark:bg-[#192134]/95 dark:shadow-black/40"
    >
      <!-- Brand Header -->
      <div class="flex flex-col items-center text-center">
        <div
          class="flex h-13 w-13 items-center justify-center rounded-2xl bg-gradient-to-br from-[#EC4899] to-[#DB2777] text-white shadow-lg shadow-[#EC4899]/25"
        >
          <Disc3 class="h-7 w-7" />
        </div>
        <div class="mt-4 flex items-center gap-2">
          <h1 class="text-xl font-bold tracking-tight text-slate-900 dark:text-white">
            SonicTag
          </h1>
          <span
            class="font-mono-code rounded-md bg-slate-100 px-1.5 py-0.5 text-[10px] font-medium text-slate-500 ring-1 ring-inset ring-slate-200/80 dark:bg-white/[0.06] dark:text-slate-400 dark:ring-white/[0.08]"
          >
            v{{ settingsStore.appVersion }}
          </span>
        </div>
        <p class="mt-1.5 text-sm font-medium text-slate-800 dark:text-slate-200">
          {{ isSetupMode ? '首次访问 · 请先设置访问密码' : '登录音乐刮削与整理中心' }}
        </p>
        <p class="mt-1 text-xs leading-relaxed text-slate-500 dark:text-slate-400">
          {{
            isSetupMode
              ? '为保护您的曲库与系统配置安全，必须先设置访问密码后才能进入系统。'
              : '请输入访问密码以继续管理您的音乐曲库。'
          }}
        </p>
      </div>

      <!-- Mandatory Setup Notice -->
      <div
        v-if="isSetupMode"
        class="mt-5 flex items-start gap-2.5 rounded-xl border border-amber-200 bg-amber-50/80 px-3.5 py-2.5 text-xs text-amber-800 dark:border-amber-500/30 dark:bg-amber-500/10 dark:text-amber-200"
      >
        <ShieldAlert class="mt-0.5 h-4 w-4 shrink-0 text-amber-600 dark:text-amber-400" />
        <span>当前尚未设置密码。在完成密码设置前，无法访问曲库或其他页面。</span>
      </div>

      <!-- Error Alert -->
      <div
        v-if="errorMessage"
        role="alert"
        class="mt-4 flex items-start gap-2 rounded-xl border border-red-200 bg-red-50 px-3.5 py-2.5 text-xs text-red-700 dark:border-red-500/30 dark:bg-red-500/10 dark:text-red-300"
      >
        <AlertCircle class="mt-0.5 h-4 w-4 shrink-0" />
        <span>{{ errorMessage }}</span>
      </div>

      <!-- Form -->
      <form class="mt-5 space-y-4" @submit.prevent="handleSubmit">
        <div>
          <label
            for="auth-password"
            class="mb-1.5 block text-xs font-medium text-slate-700 dark:text-slate-300"
          >
            {{ isSetupMode ? '设置新密码' : '访问密码' }}
          </label>
          <div class="relative">
            <Lock
              class="pointer-events-none absolute top-1/2 left-3.5 h-4 w-4 -translate-y-1/2 text-slate-400"
            />
            <input
              id="auth-password"
              v-model="password"
              :type="showPassword ? 'text' : 'password'"
              :autocomplete="isSetupMode ? 'new-password' : 'current-password'"
              :placeholder="isSetupMode ? '请输入至少 6 位密码' : '请输入访问密码'"
              autofocus
              class="h-11 w-full rounded-xl border border-slate-200 bg-slate-50 pr-10 pl-10 text-sm text-slate-900 placeholder:text-slate-400 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-white dark:placeholder:text-slate-500"
            />
            <button
              type="button"
              :aria-label="showPassword ? '隐藏密码' : '显示密码'"
              class="absolute top-1/2 right-2.5 -translate-y-1/2 cursor-pointer rounded-lg p-1.5 text-slate-400 transition-colors hover:text-slate-700 dark:hover:text-slate-200"
              @click="showPassword = !showPassword"
            >
              <EyeOff v-if="showPassword" class="h-4 w-4" />
              <Eye v-else class="h-4 w-4" />
            </button>
          </div>
        </div>

        <div v-if="isSetupMode">
          <label
            for="auth-confirm-password"
            class="mb-1.5 block text-xs font-medium text-slate-700 dark:text-slate-300"
          >
            确认新密码
          </label>
          <div class="relative">
            <Lock
              class="pointer-events-none absolute top-1/2 left-3.5 h-4 w-4 -translate-y-1/2 text-slate-400"
            />
            <input
              id="auth-confirm-password"
              v-model="confirmPassword"
              :type="showConfirm ? 'text' : 'password'"
              autocomplete="new-password"
              placeholder="请再次输入密码"
              class="h-11 w-full rounded-xl border border-slate-200 bg-slate-50 pr-10 pl-10 text-sm text-slate-900 placeholder:text-slate-400 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-white dark:placeholder:text-slate-500"
            />
            <button
              type="button"
              :aria-label="showConfirm ? '隐藏密码' : '显示密码'"
              class="absolute top-1/2 right-2.5 -translate-y-1/2 cursor-pointer rounded-lg p-1.5 text-slate-400 transition-colors hover:text-slate-700 dark:hover:text-slate-200"
              @click="showConfirm = !showConfirm"
            >
              <EyeOff v-if="showConfirm" class="h-4 w-4" />
              <Eye v-else class="h-4 w-4" />
            </button>
          </div>
        </div>

        <button
          type="submit"
          :disabled="auth.submitting"
          class="interactive-press mt-2 flex h-11 w-full cursor-pointer items-center justify-center gap-2 rounded-xl bg-[#DB2777] text-sm font-semibold text-white shadow-md shadow-[#DB2777]/20 transition-colors hover:bg-[#BE185D] disabled:cursor-not-allowed disabled:opacity-50 dark:bg-[#EC4899] dark:text-black dark:shadow-[#EC4899]/20 dark:hover:bg-[#F472B6]"
        >
          <Loader2 v-if="auth.submitting" class="h-4 w-4 animate-spin" />
          <template v-else>
            <span>{{ isSetupMode ? '设置密码并进入系统' : '登录' }}</span>
            <ArrowRight class="h-4 w-4" />
          </template>
        </button>
      </form>
    </div>
  </div>
</template>
