/**
 * Opens a <dialog> over the page, for an {@attach}. When it goes away the focus
 * returns to where it was: the element is gone before it could be closed, and
 * then the browser doesn't do it.
 */
export function modal(dialog: HTMLDialogElement) {
  const before = document.activeElement
  dialog.showModal()
  // The browser would choose the first button, which is the cross.
  if (!dialog.querySelector('[autofocus]')) dialog.focus()
  return () => {
    dialog.close()
    if (before instanceof HTMLElement && before.isConnected && (!document.activeElement || document.activeElement === document.body)) before.focus()
  }
}
