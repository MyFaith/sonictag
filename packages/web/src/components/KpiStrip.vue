<script setup lang="ts">
import { Music, Sparkles, FolderInput, CheckCircle2 } from 'lucide-vue-next';
import type { LibraryStats, TrackStatus } from '@sonictag/shared';

defineProps<{
  stats: LibraryStats;
  activeStatus: TrackStatus | 'all';
}>();

const emit = defineEmits<{
  (e: 'select', status: TrackStatus | 'all'): void;
}>();

const cards: Array<{
  id: TrackStatus | 'all';
  label: string;
  key: keyof LibraryStats;
  icon: typeof Music;
  accent: string;
}> = [
  {
    id: 'all',
    label: '全部曲目',
    key: 'total',
    icon: Music,
    accent: 'text-slate-700 dark:text-slate-200',
  },
  {
    id: 'pending_scrape',
    label: '待刮削',
    key: 'pendingScrape',
    icon: Sparkles,
    accent: 'text-[#DB2777] dark:text-[#EC4899]',
  },
  {
    id: 'pending_organize',
    label: '待整理',
    key: 'pendingOrganize',
    icon: FolderInput,
    accent: 'text-[#2563EB] dark:text-[#3B82F6]',
  },
  {
    id: 'organized',
    label: '已整理',
    key: 'organized',
    icon: CheckCircle2,
    accent: 'text-emerald-600 dark:text-emerald-400',
  },
];
</script>

<template>
  <div class="grid grid-cols-2 gap-4 sm:grid-cols-4">
    <button
      v-for="card in cards"
      :key="card.id"
      type="button"
      :class="[
        'group interactive-lift flex cursor-pointer items-center justify-between rounded-xl border p-4 text-left',
        activeStatus === card.id
          ? 'border-[#DB2777] bg-white shadow-sm ring-1 ring-inset ring-[#DB2777]/25 dark:border-[#EC4899] dark:bg-[#192134] dark:shadow-none dark:ring-[#EC4899]/30'
          : 'border-slate-200 bg-white/90 hover:border-slate-300 hover:bg-white hover:shadow-xs dark:border-white/[0.08] dark:bg-[#192134]/70 dark:hover:border-white/[0.16] dark:hover:bg-[#192134]',
      ]"
      @click="emit('select', card.id)"
    >
      <div>
        <p class="text-xs font-medium text-slate-500 dark:text-slate-400">{{ card.label }}</p>
        <p class="mt-1 text-2xl font-semibold tabular-nums text-slate-900 dark:text-white">
          {{ stats[card.key] }}
        </p>
      </div>
      <div
        class="spring-icon flex h-10 w-10 items-center justify-center rounded-lg bg-slate-100 dark:bg-white/[0.04]"
        :class="card.accent"
      >
        <component :is="card.icon" class="h-5 w-5" aria-hidden="true" />
      </div>
    </button>
  </div>
</template>
