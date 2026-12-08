<template>
  <Transition
    :name="motion === 'fade' ? 'modal-fade' : 'modal'"
    :appear="unmountAfterLeave"
    :persisted="unmountAfterLeave"
    @after-enter="afterEnter"
    @after-leave="afterLeave"
  >
    <div v-if="unmountAfterLeave && (show || retaining)" v-show="show" v-bind="$attrs">
      <slot />
    </div>
    <div v-else-if="show" v-bind="$attrs">
      <slot />
    </div>
  </Transition>
</template>

<script lang="ts">
import type { InjectionKey, Ref } from 'vue'

export const dialogEnteringKey: InjectionKey<Readonly<Ref<boolean>>> = Symbol('dialog-entering')
</script>

<script setup lang="ts">
import { provide, ref, watch } from 'vue'

defineOptions({ inheritAttrs: false })
const props = defineProps<{ show: boolean; motion: 'scale' | 'fade'; unmountAfterLeave: boolean }>()
const emit = defineEmits<{ afterEnter: []; afterLeave: [] }>()
// Keep expensive slot contents mounted until the overlay is transparent.
const retaining = ref(false)
const entering = ref(false)
if (props.unmountAfterLeave) provide(dialogEnteringKey, entering)
watch(() => props.show, show => {
  if (show && props.unmountAfterLeave) {
    retaining.value = true
    entering.value = true
  }
}, { immediate: true })

function afterEnter() {
  entering.value = false
  emit('afterEnter')
}

function afterLeave() {
  if (props.show) return
  retaining.value = false
  emit('afterLeave')
}
</script>

<style scoped>
.modal-fade-enter-active { transition: opacity 160ms ease-out; }
.modal-fade-leave-active { transition: opacity 120ms ease-in; }
.modal-fade-enter-from,
.modal-fade-leave-to { opacity: 0; }
@media (prefers-reduced-motion: reduce) {
  .modal-fade-enter-active,
  .modal-fade-leave-active { transition-duration: 1ms; }
}
</style>
