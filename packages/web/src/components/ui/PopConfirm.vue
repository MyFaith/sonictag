<script setup lang="ts">
import { computed, nextTick, onUnmounted, ref } from 'vue';
import { AlertTriangle, HelpCircle, Info } from 'lucide-vue-next';

defineOptions({ inheritAttrs: false });

const props = withDefaults(
  defineProps<{
    title: string;
    description?: string;
    confirmText?: string;
    cancelText?: string;
    variant?: PopConfirmVariant;
    placement?: PopConfirmPlacement;
    disabled?: boolean;
    block?: boolean;
  }>(),
  {
    description: '',
    confirmText: '确认',
    cancelText: '取消',
    variant: 'primary',
    placement: 'bottom-end',
    disabled: false,
    block: false,
  }
);

const emit = defineEmits<{
  (e: 'confirm'): void;
  (e: 'cancel'): void;
}>();

const open = ref(false);
const triggerRef = ref<HTMLElement | null>(null);
const popupRef = ref<HTMLElement | null>(null);
const popupStyle = ref<Record<string, string>>({});

const iconComponent = computed(() => {
  if (props.variant === 'danger' || props.variant === 'warning') {
    return AlertTriangle;
  }
  if (props.variant === 'info') {
    return Info;
  }
  return HelpCircle;
});

const iconClass = computed(() => {
  switch (props.variant) {
    case 'danger':
      return 'bg-red-50 text-red-600 dark:bg-red-500/15 dark:text-red-400';
    case 'warning':
      return 'bg-amber-50 text-amber-600 dark:bg-amber-500/15 dark:text-amber-400';
    case 'info':
      return 'bg-blue-50 text-[#2563EB] dark:bg-blue-500/15 dark:text-[#60A5FA]';
    default:
      return 'bg-pink-50 text-[#DB2777] dark:bg-[#EC4899]/15 dark:text-[#EC4899]';
  }
});

const confirmBtnClass = computed(() => {
  switch (props.variant) {
    case 'danger':
      return 'bg-red-600 text-white hover:bg-red-700 dark:bg-red-500 dark:hover:bg-red-400';
    case 'warning':
      return 'bg-amber-500 text-white hover:bg-amber-600 dark:bg-amber-500 dark:text-black dark:hover:bg-amber-400';
    case 'info':
      return 'bg-[#2563EB] text-white hover:bg-[#1D4ED8] dark:hover:bg-[#3B82F6]';
    default:
      return 'bg-[#DB2777] text-white hover:bg-[#BE185D] dark:bg-[#EC4899] dark:text-black dark:hover:bg-[#F472B6]';
  }
});

function closePopup() {
  if (!open.value) return;
  open.value = false;
  detachListeners();
}

function positionPopup() {
  const triggerEl = triggerRef.value;
  const popEl = popupRef.value;
  if (!triggerEl || !popEl) return;

  const rect = triggerEl.getBoundingClientRect();
  const popW = popEl.offsetWidth || 268;
  const popH = popEl.offsetHeight || 110;
  const gap = 8;
  const margin = 10;
  const vw = window.innerWidth;
  const vh = window.innerHeight;

  let preferTop = props.placement.startsWith('top');
  if (!preferTop && rect.bottom + gap + popH > vh - margin && rect.top - gap - popH >= margin) {
    preferTop = true;
  } else if (
    preferTop &&
    rect.top - gap - popH < margin &&
    rect.bottom + gap + popH <= vh - margin
  ) {
    preferTop = false;
  }

  let top = preferTop ? rect.top - gap - popH : rect.bottom + gap;
  top = Math.max(margin, Math.min(top, vh - popH - margin));

  let left: number;
  if (props.placement.endsWith('start')) {
    left = rect.left;
  } else if (props.placement.endsWith('end')) {
    left = rect.right - popW;
  } else {
    left = rect.left + (rect.width - popW) / 2;
  }
  left = Math.max(margin, Math.min(left, vw - popW - margin));

  popupStyle.value = {
    top: `${Math.round(top)}px`,
    left: `${Math.round(left)}px`,
  };
}

function onDocMouseDown(e: MouseEvent) {
  const target = e.target as Node | null;
  if (!target) return;
  if (triggerRef.value?.contains(target) || popupRef.value?.contains(target)) {
    return;
  }
  closePopup();
}

function onKeyDown(e: KeyboardEvent) {
  if (e.key === 'Escape') {
    e.stopPropagation();
    closePopup();
  }
}

function onScrollOrResize() {
  closePopup();
}

function attachListeners() {
  document.addEventListener('mousedown', onDocMouseDown, true);
  window.addEventListener('keydown', onKeyDown, true);
  window.addEventListener('resize', onScrollOrResize);
  window.addEventListener('scroll', onScrollOrResize, true);
}

function detachListeners() {
  document.removeEventListener('mousedown', onDocMouseDown, true);
  window.removeEventListener('keydown', onKeyDown, true);
  window.removeEventListener('resize', onScrollOrResize);
  window.removeEventListener('scroll', onScrollOrResize, true);
}

async function handleTriggerClick(e: MouseEvent) {
  if (props.disabled) return;
  const target = e.target as HTMLElement | null;
  if (target?.closest('button[disabled]')) return;

  e.stopPropagation();

  if (open.value) {
    closePopup();
    return;
  }

  // Close any other open PopConfirm instance
  if (activeCloser && activeCloser !== closePopup) {
    activeCloser();
  }
  activeCloser = closePopup;

  open.value = true;
  popupStyle.value = { visibility: 'hidden', top: '0px', left: '0px' };
  await nextTick();
  positionPopup();
  attachListeners();
}

function handleConfirm() {
  closePopup();
  emit('confirm');
}

function handleCancel() {
  closePopup();
  emit('cancel');
}

onUnmounted(() => {
  detachListeners();
  if (activeCloser === closePopup) {
    activeCloser = null;
  }
});
</script>

<script lang="ts">
export type PopConfirmVariant = 'primary' | 'info' | 'warning' | 'danger';
export type PopConfirmPlacement =
  | 'top'
  | 'top-start'
  | 'top-end'
  | 'bottom'
  | 'bottom-start'
  | 'bottom-end';

let activeCloser: (() => void) | null = null;
</script>

<template>
  <div
    ref="triggerRef"
    v-bind="$attrs"
    :class="block ? 'block w-full' : 'inline-flex'"
    @click="handleTriggerClick"
  >
    <slot />
  </div>

  <Teleport to="body">
    <Transition
      enter-active-class="transition duration-220 ease-[cubic-bezier(0.34,1.56,0.64,1)]"
      enter-from-class="opacity-0 scale-90 -translate-y-1"
      enter-to-class="opacity-100 scale-100 translate-y-0"
      leave-active-class="transition duration-120 ease-in"
      leave-from-class="opacity-100 scale-100 translate-y-0"
      leave-to-class="opacity-0 scale-95"
    >
      <div
        v-if="open"
        ref="popupRef"
        role="alertdialog"
        aria-modal="false"
        :style="popupStyle"
        class="fixed z-[60] w-[272px] rounded-xl border border-slate-200/90 bg-white p-3.5 text-left shadow-xl ring-1 ring-black/[0.04] dark:border-white/[0.12] dark:bg-[#192134] dark:shadow-black/50 dark:ring-white/[0.04]"
        @click.stop
      >
        <div class="flex items-start gap-2.5">
          <div
            :class="[
              'mt-0.5 flex h-6 w-6 shrink-0 items-center justify-center rounded-lg',
              iconClass,
            ]"
          >
            <component :is="iconComponent" class="h-3.5 w-3.5" aria-hidden="true" />
          </div>
          <div class="min-w-0 flex-1">
            <p class="text-xs font-semibold leading-snug text-slate-900 dark:text-white">
              {{ title }}
            </p>
            <p
              v-if="description"
              class="mt-1 text-[11px] leading-relaxed text-slate-500 dark:text-slate-400"
            >
              {{ description }}
            </p>
          </div>
        </div>

        <div class="mt-3 flex items-center justify-end gap-2">
          <button
            type="button"
            class="inline-flex h-7 cursor-pointer items-center justify-center rounded-md border border-slate-200 bg-white px-2.5 text-xs font-medium text-slate-600 transition-colors hover:bg-slate-100 hover:text-slate-900 dark:border-white/[0.1] dark:bg-white/[0.04] dark:text-slate-300 dark:hover:bg-white/[0.1] dark:hover:text-white"
            @click="handleCancel"
          >
            {{ cancelText }}
          </button>
          <button
            type="button"
            :class="[
              'inline-flex h-7 cursor-pointer items-center justify-center rounded-md px-2.5 text-xs font-medium transition-colors',
              confirmBtnClass,
            ]"
            @click="handleConfirm"
          >
            {{ confirmText }}
          </button>
        </div>
      </div>
    </Transition>
  </Teleport>
</template>
