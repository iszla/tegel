// From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:db9f8aa0139fc41714d1c4ad538f93f9f698bb1faf7f0eb4bec382443ac46b24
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
