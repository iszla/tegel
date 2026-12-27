import '@testing-library/jest-dom/vitest'
import '@testing-library/svelte/vitest'
import { afterEach, vi } from 'vitest'

afterEach(() => { localStorage.clear(); document.documentElement.lang = 'en'; vi.useRealTimers() })

// jsdom has no layout, no modal dialogs and no popovers. tests/browser.mjs has the real ones.
globalThis.ResizeObserver = class { observe() {} unobserve() {} disconnect() {} }
window.scrollBy = () => {}
Element.prototype.scrollIntoView = () => {}
Element.prototype.setPointerCapture = () => {}
HTMLDialogElement.prototype.showModal = function () { this.open = true }
HTMLDialogElement.prototype.show = function () { this.open = true }
HTMLDialogElement.prototype.close = function () { this.open = false }
HTMLElement.prototype.showPopover = function () { this.style.display = 'block' }
HTMLElement.prototype.hidePopover = function () { this.style.removeProperty('display') }
