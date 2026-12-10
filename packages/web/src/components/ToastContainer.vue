<script setup lang="ts">
import { CheckCircle2, AlertCircle, Info, X } from 'lucide-vue-next';
import { useLibraryStore } from '../stores/library';

const library = useLibraryStore();
</script>

<template>
  <TransitionGroup
    tag="div"
    name="toast-spring"
    class="pointer-events-none fixed right-4 bottom-4 z-50 flex w-full max-w-sm flex-col gap-2"
    aria-live="polite"
  >
    <div
      v-for="toast in library.toasts"
      :key="toast.id"
      role="status"
      :class="[
        'pointer-events-auto flex items-start gap-2.5 rounded-xl border px-3.5 py-3 text-sm shadow-xl backdrop-blur',
        toast.type === 'success'
          ? 'border-emerald-300 bg-emerald-50/95 text-emerald-900 dark:border-emerald-500/30 dark:bg-[#132229]/95 dark:text-emerald-100'
          : toast.type === 'error'
            ? 'border-red-300 bg-red-50/95 text-red-900 dark:border-red-500/40 dark:bg-[#2A141A]/95 dark:text-red-100'
            : 'border-blue-300 bg-blue-50/95 text-blue-900 dark:border-blue-500/30 dark:bg-[#152038]/95 dark:text-blue-100',
      ]"
    >
      <CheckCircle2
        v-if="toast.type === 'success'"
        class="mt-0.5 h-4 w-4 shrink-0 text-emerald-600 dark:text-emerald-400"
      />
      <AlertCircle
        v-else-if="toast.type === 'error'"
        class="mt-0.5 h-4 w-4 shrink-0 text-red-600 dark:text-red-400"
      />
      <Info v-else class="mt-0.5 h-4 w-4 shrink-0 text-blue-600 dark:text-blue-400" />
      <span class="flex-1 leading-snug">{{ toast.message }}</span>
      <button
        type="button"
        aria-label="关闭通知"
        class="cursor-pointer rounded p-0.5 text-slate-500 transition-colors hover:text-slate-900 dark:text-slate-400 dark:hover:text-white"
        @click="library.dismissToast(toast.id)"
      >
        <X class="h-4 w-4" />
      </button>
    </div>
  </TransitionGroup>
</template>
