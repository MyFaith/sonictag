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
  iconAccent: string;
  badgeActive: string;
}> = [
  {
    id: 'all',
    label: '全部曲目',
    key: 'total',
    icon: Music,
    iconAccent: 'text-slate-500 dark:text-slate-300',
    badgeActive: 'bg-[#DB2777]/15 text-[#BE185D] dark:bg-[#EC4899]/25 dark:text-pink-200',
  },
  {
    id: 'pending_scrape',
    label: '待刮削',
    key: 'pendingScrape',
    icon: Sparkles,
    iconAccent: 'text-[#DB2777] dark:text-[#EC4899]',
    badgeActive: 'bg-[#DB2777]/15 text-[#BE185D] dark:bg-[#EC4899]/25 dark:text-pink-200',
  },
  {
    id: 'pending_organize',
    label: '待整理',
    key: 'pendingOrganize',
    icon: FolderInput,
    iconAccent: 'text-[#2563EB] dark:text-[#3B82F6]',
    badgeActive: 'bg-[#DB2777]/15 text-[#BE185D] dark:bg-[#EC4899]/25 dark:text-pink-200',
  },
  {
    id: 'organized',
    label: '已整理',
    key: 'organized',
    icon: CheckCircle2,
    iconAccent: 'text-emerald-600 dark:text-emerald-400',
    badgeActive: 'bg-[#DB2777]/15 text-[#BE185D] dark:bg-[#EC4899]/25 dark:text-pink-200',
  },
];
</script>

<template>
  <div class="flex flex-wrap items-center gap-2">
    <button
      v-for="card in cards"
      :key="card.id"
      type="button"
      :class="[
        'interactive-press inline-flex h-8.5 cursor-pointer items-center gap-1.5 rounded-lg border px-3 text-xs font-medium transition-colors',
        activeStatus === card.id
          ? 'border-[#DB2777] bg-pink-50 text-[#BE185D] dark:border-[#EC4899] dark:bg-[#EC4899]/15 dark:text-pink-200'
          : 'border-slate-200 bg-white text-slate-600 hover:border-slate-300 hover:bg-slate-50 dark:border-white/[0.08] dark:bg-[#192134] dark:text-slate-300 dark:hover:border-white/[0.16] dark:hover:bg-white/[0.06]',
      ]"
      @click="emit('select', card.id)"
    >
      <component
        :is="card.icon"
        :class="[
          'h-3.5 w-3.5 shrink-0',
          activeStatus === card.id ? 'text-[#DB2777] dark:text-[#EC4899]' : card.iconAccent,
        ]"
        aria-hidden="true"
      />
      <span>{{ card.label }}</span>
      <span
        :class="[
          'rounded-full px-1.5 py-0.5 text-[10px] font-semibold leading-none tabular-nums',
          activeStatus === card.id
            ? card.badgeActive
            : 'bg-slate-100 text-slate-500 dark:bg-white/[0.08] dark:text-slate-400',
        ]"
      >
        {{ stats[card.key] }}
      </span>
    </button>
  </div>
</template>
