<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue';
import { ChevronDown, Check } from 'lucide-vue-next';

export interface MetaFieldSuggestion {
  value: string;
  sourceLabel: string;
  accentColor?: string;
  score?: number;
}

const props = withDefaults(
  defineProps<{
    modelValue: string;
    label: string;
    type?: 'text' | 'number';
    suggestions?: MetaFieldSuggestion[];
    placeholder?: string;
  }>(),
  {
    type: 'text',
    suggestions: () => [],
    placeholder: '',
  }
);

const emit = defineEmits<{
  'update:modelValue': [value: string];
}>();

const containerRef = ref<HTMLElement | null>(null);
const inputRef = ref<HTMLInputElement | null>(null);
const toggleBtnRef = ref<HTMLElement | null>(null);
const dropdownRef = ref<HTMLElement | null>(null);
const open = ref(false);
const highlightedIndex = ref(-1);
const dropdownStyle = ref<{ top: string; left: string; width: string }>({
  top: '0px',
  left: '0px',
  width: '240px',
});

const hasSuggestions = computed(() => props.suggestions.length > 0);

function updatePosition() {
  if (!containerRef.value) return;
  const rect = containerRef.value.getBoundingClientRect();
  const spaceBelow = window.innerHeight - rect.bottom;
  const estimatedHeight = Math.min(props.suggestions.length * 38 + 12, 220);
  const openUp = spaceBelow < estimatedHeight + 12 && rect.top > estimatedHeight + 12;

  dropdownStyle.value = {
    top: openUp ? `${rect.top - estimatedHeight - 4}px` : `${rect.bottom + 4}px`,
    left: `${rect.left}px`,
    width: `${rect.width}px`,
  };
}

function openDropdown() {
  if (!hasSuggestions.value) return;
  open.value = true;
  highlightedIndex.value = props.suggestions.findIndex(
    (s) => s.value === String(props.modelValue ?? '')
  );
  nextTick(updatePosition);
}

function closeDropdown() {
  open.value = false;
  highlightedIndex.value = -1;
}

function selectSuggestion(s: MetaFieldSuggestion) {
  emit('update:modelValue', s.value);
  closeDropdown();
}

function handleInput(e: Event) {
  emit('update:modelValue', (e.target as HTMLInputElement).value);
}

function handleBlur(e: FocusEvent) {
  const related = e.relatedTarget as Node | null;
  if (
    related &&
    (dropdownRef.value?.contains(related) || toggleBtnRef.value?.contains(related))
  ) {
    return;
  }
  closeDropdown();
}

function handleKeydown(e: KeyboardEvent) {
  if (!hasSuggestions.value) return;
  if (e.key === 'Escape' || e.key === 'Tab') {
    closeDropdown();
    return;
  }
  if (e.key === 'ArrowDown') {
    e.preventDefault();
    if (!open.value) {
      openDropdown();
    } else {
      highlightedIndex.value = (highlightedIndex.value + 1) % props.suggestions.length;
    }
    return;
  }
  if (e.key === 'ArrowUp') {
    e.preventDefault();
    if (!open.value) {
      openDropdown();
    } else {
      highlightedIndex.value =
        (highlightedIndex.value - 1 + props.suggestions.length) % props.suggestions.length;
    }
    return;
  }
  if (e.key === 'Enter' && open.value) {
    if (highlightedIndex.value >= 0) {
      e.preventDefault();
      const picked = props.suggestions[highlightedIndex.value];
      if (picked) selectSuggestion(picked);
    } else {
      closeDropdown();
    }
  }
}

function handleDocMouseDown(e: MouseEvent) {
  const target = e.target as Node | null;
  if (!target) return;
  if (inputRef.value?.contains(target)) return;
  if (toggleBtnRef.value?.contains(target)) return;
  if (dropdownRef.value?.contains(target)) return;
  closeDropdown();
}

watch(
  () => props.suggestions,
  (next) => {
    if (!next || next.length === 0) {
      closeDropdown();
    }
  }
);

watch(open, (val) => {
  if (val) {
    window.addEventListener('scroll', updatePosition, true);
    window.addEventListener('resize', updatePosition);
  } else {
    window.removeEventListener('scroll', updatePosition, true);
    window.removeEventListener('resize', updatePosition);
  }
});

onMounted(() => {
  document.addEventListener('mousedown', handleDocMouseDown, true);
});

onUnmounted(() => {
  document.removeEventListener('mousedown', handleDocMouseDown, true);
  window.removeEventListener('scroll', updatePosition, true);
  window.removeEventListener('resize', updatePosition);
});
</script>

<template>
  <div ref="containerRef" class="relative">
    <div class="mb-1 flex items-center justify-between">
      <span class="block text-xs font-medium text-slate-600 dark:text-slate-400">
        {{ label }}
      </span>
      <span
        v-if="hasSuggestions"
        class="text-[10px] text-slate-400 dark:text-slate-500"
      >
        {{ suggestions.length }} 个可选
      </span>
    </div>

    <div class="relative">
      <input
        ref="inputRef"
        :value="modelValue"
        :type="type"
        :placeholder="placeholder"
        :class="[
          'h-9 w-full rounded-lg border border-slate-200 bg-slate-50 px-3 text-sm text-slate-900 transition-colors focus:border-[#DB2777] focus:outline-none dark:border-white/[0.1] dark:bg-[#0F172A] dark:text-white dark:focus:border-[#EC4899]',
          hasSuggestions ? 'pr-8' : '',
        ]"
        @input="handleInput"
        @focus="openDropdown"
        @blur="handleBlur"
        @keydown="handleKeydown"
      />
      <button
        v-if="hasSuggestions"
        ref="toggleBtnRef"
        type="button"
        tabindex="-1"
        title="查看其他匹配来源的值"
        class="absolute inset-y-0 right-0 flex w-7 cursor-pointer items-center justify-center text-slate-400 transition-colors hover:text-slate-700 dark:text-slate-500 dark:hover:text-slate-200"
        @mousedown.prevent="open ? closeDropdown() : (inputRef?.focus(), openDropdown())"
      >
        <ChevronDown
          :class="['h-3.5 w-3.5 transition-transform duration-150', open ? 'rotate-180' : '']"
        />
      </button>
    </div>

    <Teleport to="body">
      <div
        v-if="open && hasSuggestions"
        ref="dropdownRef"
        :style="dropdownStyle"
        class="fixed z-[9999] max-h-[220px] overflow-y-auto rounded-xl border border-slate-200 bg-white p-1 shadow-xl dark:border-white/[0.12] dark:bg-[#192134] dark:shadow-black/50"
      >
        <button
          v-for="(item, idx) in suggestions"
          :key="`${item.value}-${idx}`"
          type="button"
          :class="[
            'flex w-full cursor-pointer items-center justify-between gap-2 rounded-lg px-2.5 py-1.5 text-left text-xs transition-colors',
            idx === highlightedIndex
              ? 'bg-pink-50 text-pink-700 dark:bg-[#EC4899]/15 dark:text-pink-200'
              : 'text-slate-700 hover:bg-slate-100 dark:text-slate-200 dark:hover:bg-white/[0.06]',
          ]"
          @mousedown.prevent="selectSuggestion(item)"
        >
          <span class="min-w-0 flex-1 truncate font-medium">
            {{ item.value }}
          </span>
          <span class="flex shrink-0 items-center gap-1.5">
            <span
              class="inline-flex items-center gap-1 rounded bg-slate-100 px-1.5 py-0.5 text-[10px] text-slate-500 dark:bg-white/[0.06] dark:text-slate-400"
            >
              <span
                v-if="item.accentColor"
                class="h-1.5 w-1.5 rounded-full"
                :style="{ backgroundColor: item.accentColor }"
              />
              {{ item.sourceLabel }}
              <template v-if="item.score !== undefined"> · {{ item.score }}%</template>
            </span>
            <Check
              v-if="item.value === String(modelValue ?? '')"
              class="h-3.5 w-3.5 text-[#DB2777] dark:text-[#EC4899]"
            />
          </span>
        </button>
      </div>
    </Teleport>
  </div>
</template>
