<template>
  <div class="mt-2 space-y-2">
    <div class="flex items-center gap-2">
      <span class="mr-auto text-sm font-medium text-gray-700 dark:text-gray-200">{{ t('imageStudio.mask') }}</span>
      <input ref="input" class="sr-only" type="file" accept="image/png,image/jpeg,image/webp" :disabled="disabled" @change="upload" />
      <button type="button" class="btn btn-secondary btn-sm" :disabled="disabled" @click="input?.click()">{{ t('imageStudio.uploadMask') }}</button>
      <button type="button" class="btn btn-secondary btn-sm" :disabled="disabled || !baseUrl" @click="openEditor">{{ t('imageStudio.paintMask') }}</button>
    </div>
    <div v-if="modelValue" class="flex items-center gap-2 rounded-md bg-gray-50 p-1.5 text-xs dark:bg-dark-800">
      <img :src="previewUrl" :alt="t('imageStudio.mask')" class="h-10 w-12 rounded object-contain" />
      <span class="min-w-0 flex-1 truncate">{{ modelValue.name }}</span>
      <button type="button" class="p-2 text-gray-400 hover:text-red-600" :title="t('imageStudio.removeImage')" :disabled="disabled" @click="emit('update:modelValue', null)">
        <Icon name="trash" size="xs" />
      </button>
    </div>
    <p v-if="error" class="text-xs text-red-600" role="alert">{{ error }}</p>
    <BaseDialog v-if="open" :show="open" :title="t('imageStudio.paintMask')" width="extra-wide" @close="open = false">
      <p class="mb-3 text-sm text-gray-600 dark:text-gray-300">{{ t('imageStudio.paintHint') }}</p>
      <div class="flex justify-center overflow-hidden rounded-lg bg-gray-100 dark:bg-dark-800">
        <div class="relative">
          <img :src="baseUrl" class="block max-h-[55vh] max-w-full" :alt="t('imageStudio.baseImage')" draggable="false" @load="setup" />
          <canvas
            ref="canvas" class="absolute inset-0 h-full w-full cursor-crosshair touch-none opacity-60"
            @pointerdown.prevent="start" @pointermove.prevent="move" @pointerup="stop" @pointercancel="stop" @lostpointercapture="stop"
          />
        </div>
      </div>
      <div class="mt-3 flex flex-wrap items-center gap-3 text-sm">
        <label class="flex flex-1 items-center gap-2 whitespace-nowrap">
          {{ t('imageStudio.brush') }}
          <input v-model.number="brush" type="range" min="1" max="30" class="w-full min-w-16 accent-primary-600" />
          <span class="w-9 tabular-nums">{{ brush }}%</span>
        </label>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="!strokes.length" @click="undo">{{ t('imageStudio.undo') }}</button>
        <button type="button" class="btn btn-secondary btn-sm" :disabled="!strokes.length" @click="clear">{{ t('imageStudio.clearMask') }}</button>
      </div>
      <p v-if="error" class="mt-2 text-xs text-red-600" role="alert">{{ error }}</p>
      <template #footer>
        <button type="button" class="btn btn-secondary" @click="open = false">{{ t('imageStudio.cancel') }}</button>
        <button type="button" class="btn btn-primary" :disabled="!strokes.length || saving" @click="save">{{ t('imageStudio.useMask') }}</button>
      </template>
    </BaseDialog>
  </div>
</template>

<script setup lang="ts">
import { ref, shallowRef, triggerRef, watch } from 'vue'
import { useI18n } from 'vue-i18n'
import BaseDialog from '@/components/common/BaseDialog.vue'
import Icon from '@/components/icons/Icon.vue'
import { MAX_SOURCE_IMAGE_BYTES, MAX_SOURCE_IMAGE_MB } from './capabilities'

const props = defineProps<{ modelValue: File | null; baseUrl?: string; disabled: boolean }>()
const emit = defineEmits<{ 'update:modelValue': [file: File | null] }>()
const { t } = useI18n()
const input = ref<HTMLInputElement>()
const previewUrl = ref('')
const open = ref(false)
const error = ref('')
const saving = ref(false)
const brush = ref(8)
const canvas = ref<HTMLCanvasElement>()
type Point = { x: number; y: number }
type Stroke = { width: number; points: Point[] }
const strokes = shallowRef<Stroke[]>([])
let pointer: number | null = null

watch(() => props.modelValue, (file, _, onCleanup) => {
  const url = file ? URL.createObjectURL(file) : ''
  previewUrl.value = url
  if (url) onCleanup(() => URL.revokeObjectURL(url))
}, { immediate: true })

function upload(event: Event) {
  const element = event.target as HTMLInputElement
  const file = element.files?.[0]
  element.value = ''
  if (!file) return
  if (!['image/png', 'image/jpeg', 'image/webp'].includes(file.type)) error.value = t('imageStudio.sourceImageTypeError')
  else if (file.size > MAX_SOURCE_IMAGE_BYTES) error.value = t('imageStudio.sourceImageSizeError', { maxMB: MAX_SOURCE_IMAGE_MB })
  else {
    error.value = ''
    emit('update:modelValue', file)
  }
}

function openEditor() {
  clear()
  error.value = ''
  open.value = true
}

function setup(event: Event) {
  const image = event.target as HTMLImageElement
  if (!canvas.value) return
  if (image.naturalWidth * image.naturalHeight > 20_000_000) {
    error.value = t('imageStudio.maskPixels')
    return
  }
  canvas.value.width = image.naturalWidth
  canvas.value.height = image.naturalHeight
  clear()
}

function point(event: PointerEvent): Point {
  const c = canvas.value!
  const rect = c.getBoundingClientRect()
  return { x: (event.clientX - rect.left) * c.width / rect.width, y: (event.clientY - rect.top) * c.height / rect.height }
}

function segment(stroke: Stroke, from: Point, to: Point) {
  const ctx = canvas.value?.getContext('2d')
  if (!ctx) return
  ctx.lineCap = 'round'
  ctx.lineWidth = stroke.width
  ctx.strokeStyle = '#fff'
  ctx.beginPath()
  ctx.moveTo(from.x, from.y)
  ctx.lineTo(to.x, to.y)
  ctx.stroke()
}

function start(event: PointerEvent) {
  const c = canvas.value
  if (!c || pointer !== null || !event.isPrimary || error.value || saving.value) return
  pointer = event.pointerId
  c.setPointerCapture(pointer)
  const p = point(event)
  const stroke = { width: Math.min(c.width, c.height) * brush.value / 100, points: [p] }
  strokes.value.push(stroke)
  triggerRef(strokes)
  segment(stroke, p, p)
}

function move(event: PointerEvent) {
  if (event.pointerId !== pointer) return
  const stroke = strokes.value[strokes.value.length - 1]
  const p = point(event)
  segment(stroke, stroke.points[stroke.points.length - 1], p)
  stroke.points.push(p)
}

function stop() { pointer = null }

function clear() {
  stop()
  strokes.value = []
  const c = canvas.value
  if (c) c.getContext('2d')?.clearRect(0, 0, c.width, c.height)
}

function undo() {
  const remaining = strokes.value.slice(0, -1)
  clear()
  strokes.value = remaining
  for (const stroke of remaining) {
    stroke.points.forEach((p, i) => segment(stroke, stroke.points[Math.max(0, i - 1)], p))
  }
}

function save() {
  const c = canvas.value
  if (!c || saving.value) return
  const mask = document.createElement('canvas')
  mask.width = c.width
  mask.height = c.height
  const ctx = mask.getContext('2d', { alpha: false })
  if (!ctx) return
  ctx.fillStyle = '#000'
  ctx.fillRect(0, 0, c.width, c.height)
  ctx.drawImage(c, 0, 0)
  saving.value = true
  mask.toBlob(blob => {
    saving.value = false
    if (!blob || !open.value) return
    emit('update:modelValue', new File([blob], 'mask.png', { type: 'image/png' }))
    open.value = false
  }, 'image/png')
}
</script>
