<script setup lang="ts">
import { ref, watch } from 'vue';
import { Folder, ArrowUp, X, Check } from 'lucide-vue-next';
import type { DirectoryEntry } from '@sonictag/shared';
import { api } from '../api/client';

const props = defineProps<{
  open: boolean;
  initialDir?: string;
  title?: string;
}>();

const emit = defineEmits<{
  (e: 'close'): void;
  (e: 'select', dir: string): void;
}>();

const currentDir = ref('');
const parentDir = ref<string | null>(null);
const entries = ref<DirectoryEntry[]>([]);
const loading = ref(false);
const errorMsg = ref('');

async function load(dir?: string) {
  loading.value = true;
  errorMsg.value = '';
  try {
    const res = await api.browseDir(dir);
    currentDir.value = res.current;
    parentDir.value = res.parent;
    entries.value = res.entries;
  } catch (err) {
    errorMsg.value = err instanceof Error ? err.message : '无法读取目录';
  } finally {
    loading.value = false;
  }
}

watch(
  () => props.open,
  (isOpen) => {
    if (isOpen) {
      load(props.initialDir || undefined);
    }
  }
);
</script>

<template>
  <Teleport to="body">
    <Transition name="modal-spring">
      <div
        v-if="open"
        class="fixed inset-0 z-50 flex items-center justify-center bg-black/60 p-4 backdrop-blur-xs"
        role="dialog"
        aria-modal="true"
        @click.self="emit('close')"
      >
        <div
          class="modal-panel flex max-h-[80vh] w-full max-w-xl flex-col overflow-hidden rounded-2xl border border-slate-200 bg-white shadow-2xl dark:border-white/[0.1] dark:bg-[#192134]"
        >
      <div
        class="flex items-center justify-between border-b border-slate-200 px-5 py-4 dark:border-white/[0.08]"
      >
        <h3 class="text-base font-semibold text-slate-900 dark:text-white">
          {{ title || '选择服务器目录' }}
        </h3>
        <button
          type="button"
          aria-label="关闭目录选择"
          class="cursor-pointer rounded-lg p-1.5 text-slate-500 transition-colors hover:bg-slate-100 hover:text-slate-900 dark:text-slate-400 dark:hover:bg-white/[0.06] dark:hover:text-white"
          @click="emit('close')"
        >
          <X class="h-4.5 w-4.5" />
        </button>
      </div>

      <div
        class="border-b border-slate-200 bg-slate-50 px-5 py-3 dark:border-white/[0.08] dark:bg-[#0F172A]/60"
      >
        <div class="flex items-center gap-2">
          <button
            type="button"
            :disabled="!parentDir || loading"
            class="flex h-9 cursor-pointer items-center gap-1 rounded-lg border border-slate-200 bg-white px-2.5 text-xs font-medium text-slate-700 transition-colors hover:bg-slate-100 disabled:cursor-not-allowed disabled:opacity-40 dark:border-white/[0.1] dark:bg-[#192134] dark:text-slate-200 dark:hover:bg-white/[0.08]"
            @click="parentDir && load(parentDir)"
          >
            <ArrowUp class="h-3.5 w-3.5" />
            上级
          </button>
          <input
            v-model="currentDir"
            type="text"
            class="font-mono-code h-9 flex-1 rounded-lg border border-slate-200 bg-white px-3 text-xs text-slate-900 dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-slate-200"
            @keyup.enter="load(currentDir)"
          />
          <button
            type="button"
            class="h-9 cursor-pointer rounded-lg bg-slate-200/80 px-3 text-xs font-medium text-slate-800 transition-colors hover:bg-slate-300/80 dark:bg-white/[0.08] dark:text-white dark:hover:bg-white/[0.14]"
            @click="load(currentDir)"
          >
            前往
          </button>
        </div>
        <p v-if="errorMsg" class="mt-2 text-xs text-red-600 dark:text-red-400">{{ errorMsg }}</p>
      </div>

      <div class="flex-1 overflow-y-auto p-3">
        <div v-if="loading" class="py-12 text-center text-sm text-slate-500 dark:text-slate-400">
          正在读取目录...
        </div>
        <div
          v-else-if="entries.length === 0"
          class="py-12 text-center text-sm text-slate-500 dark:text-slate-400"
        >
          当前目录下没有子文件夹
        </div>
        <div v-else class="space-y-1">
          <button
            v-for="entry in entries"
            :key="entry.path"
            type="button"
            class="flex w-full cursor-pointer items-center gap-2.5 rounded-lg px-3 py-2 text-left text-sm text-slate-700 transition-colors hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-white/[0.06]"
            @click="load(entry.path)"
          >
            <Folder class="h-4 w-4 shrink-0 text-[#DB2777] dark:text-[#EC4899]" />
            <span class="truncate">{{ entry.name }}</span>
          </button>
        </div>
      </div>

      <div
        class="flex items-center justify-end gap-2.5 border-t border-slate-200 px-5 py-3.5 dark:border-white/[0.08]"
      >
        <button
          type="button"
          class="cursor-pointer rounded-lg border border-slate-200 px-4 py-2 text-sm text-slate-600 transition-colors hover:bg-slate-100 dark:border-white/[0.1] dark:text-slate-300 dark:hover:bg-white/[0.06]"
          @click="emit('close')"
        >
          取消
        </button>
        <button
          type="button"
          class="flex cursor-pointer items-center gap-1.5 rounded-lg bg-[#DB2777] px-4 py-2 text-sm font-medium text-white transition-colors hover:bg-[#BE185D] dark:bg-[#EC4899] dark:text-black dark:hover:bg-[#F472B6]"
          @click="emit('select', currentDir)"
        >
          <Check class="h-4 w-4" />
          选择此目录
        </button>
      </div>
    </div>
      </div>
    </Transition>
  </Teleport>
</template>
