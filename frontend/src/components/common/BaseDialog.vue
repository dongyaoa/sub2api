<template>
  <Teleport to="body">
    <BaseDialogOverlay
      :show="show"
      :motion="motion"
      :unmount-after-leave="unmountAfterLeave"
      class="modal-overlay"
      :style="zIndexStyle"
      :aria-labelledby="dialogId"
      role="dialog"
      aria-modal="true"
      @click.self="handleClose"
      @after-enter="emit('afterEnter')"
      @after-leave="afterLeave"
    >
      <!-- Modal panel -->
      <div ref="dialogRef" :class="['modal-content', widthClasses]" @click.stop>
        <!-- Header -->
        <div class="modal-header">
          <h3 :id="dialogId" class="modal-title">
            {{ title }}
          </h3>
          <button
            v-if="showCloseButton"
            @click="emit('close')"
            class="-mr-2 rounded-xl p-2 text-gray-400 transition-colors hover:bg-gray-100 hover:text-gray-600 focus:outline-none focus-visible:ring-2 focus-visible:ring-primary-500/30 focus-visible:ring-offset-2 dark:text-dark-500 dark:hover:bg-dark-700 dark:hover:text-dark-300 dark:focus-visible:ring-offset-dark-900"
            aria-label="Close modal"
          >
            <Icon name="x" size="md" />
          </button>
        </div>

        <!-- Body -->
        <div ref="modalBodyRef" class="modal-body">
          <slot></slot>
        </div>

        <!-- Footer -->
        <div v-if="$slots.footer" class="modal-footer">
          <slot name="footer"></slot>
        </div>
      </div>
    </BaseDialogOverlay>
  </Teleport>
</template>

<script lang="ts">
import { shallowReactive } from 'vue'
let dialogIdCounter = 0
const openDialogs = shallowReactive<string[]>([])

function syncDialogScrollLock() {
  document.body.classList.toggle('modal-open', openDialogs.length > 0)
}
</script>

<script setup lang="ts">
import { computed, watch, onMounted, onUnmounted, ref, nextTick } from 'vue'
import Icon from '@/components/icons/Icon.vue'
import BaseDialogOverlay from './BaseDialogOverlay.vue'

// 生成唯一ID以避免多个对话框时ID冲突
const dialogId = `modal-title-${++dialogIdCounter}`

// 焦点管理
const dialogRef = ref<HTMLElement | null>(null)
const modalBodyRef = ref<HTMLElement | null>(null)
let previousActiveElement: HTMLElement | null = null

type DialogWidth = 'narrow' | 'normal' | 'wide' | 'extra-wide' | 'full'

interface Props {
  show: boolean
  title: string
  width?: DialogWidth
  closeOnEscape?: boolean
  closeOnClickOutside?: boolean
  showCloseButton?: boolean
  zIndex?: number
  motion?: 'scale' | 'fade'
  unmountAfterLeave?: boolean
}

interface Emits {
  (e: 'close'): void
  (e: 'afterEnter'): void
  (e: 'afterLeave'): void
}

const props = withDefaults(defineProps<Props>(), {
  width: 'normal',
  closeOnEscape: true,
  closeOnClickOutside: false,
  showCloseButton: true,
  zIndex: 50,
  motion: 'scale',
  unmountAfterLeave: false
})

const emit = defineEmits<Emits>()

// Custom z-index style (overrides the default z-50 from CSS)
const zIndexStyle = computed(() => {
  const zIndex = props.zIndex + Math.max(0, openDialogs.indexOf(dialogId)) * 10
  return zIndex !== 50 ? { zIndex } : undefined
})
const isTopDialog = () => openDialogs.at(-1) === dialogId

function releaseDialog() {
  const wasTop = isTopDialog()
  const index = openDialogs.indexOf(dialogId)
  if (index >= 0) openDialogs.splice(index, 1)
  syncDialogScrollLock()
  if (wasTop && previousActiveElement?.isConnected) previousActiveElement.focus({ preventScroll: props.unmountAfterLeave })
  previousActiveElement = null
}

function afterLeave() {
  if (props.unmountAfterLeave) releaseDialog()
  emit('afterLeave')
}

const widthClasses = computed(() => {
  // Width guidance: narrow=confirm/short prompts, normal=standard forms,
  // wide=multi-section forms or rich content, extra-wide=analytics/tables,
  // full=full-screen or very dense layouts.
  const widths: Record<DialogWidth, string> = {
    narrow: 'max-w-md',
    normal: 'max-w-lg',
    wide: 'w-full sm:max-w-2xl md:max-w-3xl lg:max-w-4xl',
    'extra-wide': 'w-full sm:max-w-3xl md:max-w-4xl lg:max-w-5xl xl:max-w-6xl',
    full: 'w-full sm:max-w-4xl md:max-w-5xl lg:max-w-6xl xl:max-w-7xl'
  }
  return widths[props.width]
})

const handleClose = () => {
  if (props.closeOnClickOutside && isTopDialog()) {
    emit('close')
  }
}

const handleEscape = (event: KeyboardEvent) => {
  if (props.show && props.closeOnEscape && isTopDialog() && event.key === 'Escape') {
    emit('close')
  }
}

// Prevent body scroll when modal is open and manage focus
watch(
  () => props.show,
  async (isOpen) => {
    if (isOpen) {
      // 保存当前焦点元素
      if (!openDialogs.includes(dialogId)) {
        previousActiveElement = document.activeElement as HTMLElement
        openDialogs.push(dialogId)
      }
      // 使用CSS类而不是直接操作style,更易于管理多个对话框
      syncDialogScrollLock()

      // 等待DOM更新后设置焦点到对话框
      await nextTick()
      if (!props.show || !isTopDialog()) return
      if (modalBodyRef.value) {
        modalBodyRef.value.scrollTop = 0
      }
      if (dialogRef.value) {
        const firstFocusable = dialogRef.value.querySelector<HTMLElement>(
          'button, [href], input, select, textarea, [tabindex]:not([tabindex="-1"])'
        )
        firstFocusable?.focus({ preventScroll: props.unmountAfterLeave })
      }
    } else if (!props.unmountAfterLeave) {
      releaseDialog()
    }
  },
  { immediate: true }
)

onMounted(() => {
  document.addEventListener('keydown', handleEscape)
})

onUnmounted(() => {
  document.removeEventListener('keydown', handleEscape)
  // 确保组件卸载时移除滚动锁定
  releaseDialog()
})
</script>
