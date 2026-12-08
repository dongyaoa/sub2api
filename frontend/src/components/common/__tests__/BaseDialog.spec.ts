import { afterEach, describe, expect, it, vi } from 'vitest'
import { mount } from '@vue/test-utils'
import { defineComponent, nextTick, onUnmounted } from 'vue'
import BaseDialog from '../BaseDialog.vue'

vi.mock('vue-i18n', () => ({
  useI18n: () => ({ t: (key: string) => key })
}))

describe('BaseDialog', () => {
  afterEach(() => {
    document.body.innerHTML = ''
    document.body.classList.remove('modal-open')
  })

  it('keeps parent scroll locked and focused while Escape closes only the top dialog', async () => {
    const parent = mount(BaseDialog, { attachTo: document.body, props: { show: true, title: 'Parent' }, slots: { default: '<button data-open-child>Open works</button>' } })
    await nextTick()
    const trigger = document.body.querySelector<HTMLButtonElement>('[data-open-child]')!
    trigger.focus()
    const child = mount(BaseDialog, { attachTo: document.body, props: { show: true, title: 'Works' } })
    const hidden = mount(BaseDialog, { attachTo: document.body, props: { show: false, title: 'Settings' } })
    await nextTick()
    expect(document.body.classList.contains('modal-open')).toBe(true)
    expect(document.body.querySelectorAll<HTMLElement>('.modal-overlay')[1].style.zIndex).toBe('60')
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    expect(child.emitted('close')).toHaveLength(1)
    expect(parent.emitted('close')).toBeUndefined()
    await child.setProps({ show: false })
    hidden.unmount()
    child.unmount()
    expect(document.body.classList.contains('modal-open')).toBe(true)
    expect(document.activeElement).toBe(trigger)
    document.dispatchEvent(new KeyboardEvent('keydown', { key: 'Escape' }))
    expect(parent.emitted('close')).toHaveLength(1)
    parent.unmount()
    expect(document.body.classList.contains('modal-open')).toBe(false)
  })

  it('resets body scroll position when reopened', async () => {
    const wrapper = mount(BaseDialog, {
      attachTo: document.body,
      props: { show: false, title: 'Details' },
      slots: { default: '<div style="height: 2000px">content</div>' },
      global: { stubs: { Icon: true } }
    })

    await wrapper.setProps({ show: true })
    await nextTick()
    const body = document.body.querySelector<HTMLElement>('.modal-body')
    expect(body).not.toBeNull()
    body!.scrollTop = 480

    await wrapper.setProps({ show: false })
    await wrapper.setProps({ show: true })
    await nextTick()

    expect(document.body.querySelector<HTMLElement>('.modal-body')?.scrollTop).toBe(0)
    wrapper.unmount()
  })

  it('fades on first mount and retains the content, focus and scroll lock until the exit finishes', async () => {
    const disposed = vi.fn()
    const trigger = document.createElement('button')
    document.body.appendChild(trigger)
    trigger.focus()
    const wrapper = mount(BaseDialog, {
      props: { show: true, title: 'Monitor', motion: 'fade', unmountAfterLeave: true },
      slots: { default: defineComponent({ setup() { onUnmounted(disposed); return () => 'Preview' } }) },
      global: { stubs: { transition: false } }
    })
    try {
      await nextTick()
      const dialog = document.body.querySelector<HTMLElement>('[role="dialog"]')!
      expect(dialog.classList.contains('modal-fade-enter-active')).toBe(true)
      await wrapper.setProps({ show: false })
      expect(dialog.classList.contains('modal-fade-leave-active')).toBe(true)
      expect(document.body.classList.contains('modal-open')).toBe(true)
      expect(dialog.contains(document.activeElement)).toBe(true)
      expect(disposed).not.toHaveBeenCalled()

      await vi.waitFor(() => expect(wrapper.emitted('afterLeave')).toHaveLength(1))
      expect(disposed).toHaveBeenCalledTimes(1)
      expect(dialog.isConnected).toBe(false)
      expect(document.activeElement).toBe(trigger)
      expect(document.body.classList.contains('modal-open')).toBe(false)
    } finally {
      wrapper.unmount()
    }
  })
})
