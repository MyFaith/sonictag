<script setup lang="ts">
import { Check, Minus } from 'lucide-vue-next';

const props = withDefaults(
  defineProps<{
    modelValue: boolean;
    indeterminate?: boolean;
    disabled?: boolean;
    ariaLabel?: string;
  }>(),
  {
    indeterminate: false,
    disabled: false,
    ariaLabel: undefined,
  }
);

const emit = defineEmits<{
  (e: 'update:modelValue', value: boolean): void;
  (e: 'change', value: boolean): void;
}>();

function toggle() {
  if (props.disabled) return;
  const next = !props.modelValue;
  emit('update:modelValue', next);
  emit('change', next);
}
</script>

<template>
  <button
    type="button"
    role="checkbox"
    :aria-checked="indeterminate ? 'mixed' : modelValue"
    :aria-label="ariaLabel"
    :disabled="disabled"
    :class="[
      'inline-flex h-[18px] w-[18px] shrink-0 items-center justify-center rounded-[5px] border transition-all duration-150',
      disabled ? 'cursor-not-allowed opacity-45' : 'cursor-pointer',
      modelValue || indeterminate
        ? 'border-[#DB2777] bg-[#DB2777] text-white shadow-xs dark:border-[#EC4899] dark:bg-[#EC4899] dark:text-black'
        : 'border-slate-300 bg-white hover:border-[#DB2777]/70 dark:border-white/20 dark:bg-[#0F172A] dark:hover:border-[#EC4899]/70',
    ]"
    @click="toggle"
  >
    <Minus
      v-if="indeterminate && !modelValue"
      class="h-3 w-3 stroke-[3]"
      aria-hidden="true"
    />
    <Check
      v-else-if="modelValue"
      class="h-3 w-3 stroke-[3]"
      aria-hidden="true"
    />
  </button>
</template>
