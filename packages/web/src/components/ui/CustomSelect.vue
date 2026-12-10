<script setup lang="ts">
import { computed, onMounted, onUnmounted, ref } from 'vue';
import { ChevronDown, Check } from 'lucide-vue-next';

export interface SelectOption<T extends string | number = string> {
  label: string;
  value: T;
}

const props = withDefaults(
  defineProps<{
    modelValue: string | number;
    options: Array<SelectOption<string | number>>;
    placeholder?: string;
    disabled?: boolean;
    size?: 'sm' | 'md';
    placement?: 'bottom' | 'top';
    ariaLabel?: string;
  }>(),
  {
    placeholder: '请选择',
    disabled: false,
    size: 'md',
    placement: 'bottom',
    ariaLabel: undefined,
  }
);

const emit = defineEmits<{
  (e: 'update:modelValue', value: string | number): void;
}>();

const open = ref(false);
const rootRef = ref<HTMLElement | null>(null);
const highlightedIndex = ref(-1);

const selectedOption = computed(() =>
  props.options.find((opt) => opt.value === props.modelValue)
);

function toggleOpen() {
  if (props.disabled) return;
  open.value = !open.value;
  if (open.value) {
    highlightedIndex.value = props.options.findIndex(
      (opt) => opt.value === props.modelValue
    );
  }
}

function selectOption(opt: SelectOption<string | number>) {
  emit('update:modelValue', opt.value);
  open.value = false;
}

function handleKeydown(e: KeyboardEvent) {
  if (props.disabled) return;
  if (e.key === 'Escape') {
    open.value = false;
    return;
  }
  if (e.key === 'ArrowDown') {
    e.preventDefault();
    if (!open.value) {
      open.value = true;
      highlightedIndex.value = Math.max(
        0,
        props.options.findIndex((o) => o.value === props.modelValue)
      );
    } else {
      highlightedIndex.value = (highlightedIndex.value + 1) % props.options.length;
    }
    return;
  }
  if (e.key === 'ArrowUp') {
    e.preventDefault();
    if (!open.value) {
      open.value = true;
      highlightedIndex.value = Math.max(
        0,
        props.options.findIndex((o) => o.value === props.modelValue)
      );
    } else {
      highlightedIndex.value =
        (highlightedIndex.value - 1 + props.options.length) % props.options.length;
    }
    return;
  }
  if (e.key === 'Enter' && open.value && highlightedIndex.value >= 0) {
    e.preventDefault();
    const opt = props.options[highlightedIndex.value];
    if (opt) selectOption(opt);
  }
}

function handleOutsideClick(e: MouseEvent) {
  if (!open.value) return;
  if (rootRef.value && !rootRef.value.contains(e.target as Node)) {
    open.value = false;
  }
}

onMounted(() => {
  document.addEventListener('mousedown', handleOutsideClick);
});

onUnmounted(() => {
  document.removeEventListener('mousedown', handleOutsideClick);
});
</script>

<template>
  <div ref="rootRef" class="relative inline-block">
    <button
      type="button"
      role="combobox"
      aria-haspopup="listbox"
      :aria-expanded="open"
      :aria-label="ariaLabel"
      :disabled="disabled"
      :class="[
        'flex w-full items-center justify-between gap-2 rounded-lg border text-left transition-colors duration-150',
        disabled ? 'cursor-not-allowed opacity-45' : 'cursor-pointer',
        size === 'sm' ? 'h-7 px-2.5 text-xs' : 'h-10 px-3 text-sm',
        open
          ? 'border-[#DB2777] bg-white text-slate-900 ring-1 ring-inset ring-[#DB2777]/30 dark:border-[#EC4899] dark:bg-[#192134] dark:text-white dark:ring-[#EC4899]/35'
          : 'border-slate-200 bg-white text-slate-700 hover:border-slate-300 dark:border-white/[0.1] dark:bg-[#192134] dark:text-slate-200 dark:hover:border-white/[0.2]',
      ]"
      @click="toggleOpen"
      @keydown="handleKeydown"
    >
      <span class="truncate">
        {{ selectedOption?.label ?? placeholder }}
      </span>
      <ChevronDown
        :class="[
          'shrink-0 text-slate-400 transition-transform duration-150',
          size === 'sm' ? 'h-3.5 w-3.5' : 'h-4 w-4',
          open ? 'rotate-180 text-[#DB2777] dark:text-[#EC4899]' : '',
        ]"
        aria-hidden="true"
      />
    </button>

    <div
      v-if="open"
      role="listbox"
      :class="[
        'absolute z-50 max-h-60 min-w-full overflow-y-auto rounded-xl border border-slate-200 bg-white p-1 shadow-xl dark:border-white/[0.12] dark:bg-[#192134]',
        placement === 'top' ? 'bottom-full mb-1.5' : 'top-full mt-1.5',
      ]"
    >
      <button
        v-for="(opt, idx) in options"
        :key="String(opt.value)"
        type="button"
        role="option"
        :aria-selected="opt.value === modelValue"
        :class="[
          'flex w-full cursor-pointer items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left transition-colors duration-100',
          size === 'sm' ? 'text-xs' : 'text-sm',
          opt.value === modelValue
            ? 'bg-pink-50 font-medium text-[#BE185D] dark:bg-[#EC4899]/15 dark:text-pink-200'
            : highlightedIndex === idx
              ? 'bg-slate-100 text-slate-900 dark:bg-white/[0.08] dark:text-white'
              : 'text-slate-700 hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-white/[0.06]',
        ]"
        @mouseenter="highlightedIndex = idx"
        @click="selectOption(opt)"
      >
        <span class="truncate">{{ opt.label }}</span>
        <Check
          v-if="opt.value === modelValue"
          class="h-3.5 w-3.5 shrink-0 text-[#DB2777] dark:text-[#EC4899]"
          aria-hidden="true"
        />
      </button>
    </div>
  </div>
</template>
