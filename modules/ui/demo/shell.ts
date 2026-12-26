import '../browser/ui/tegel.css'
import { mount } from 'svelte'
import Shell from './Shell.svelte'
import SignIn from './SignIn.svelte'

// As the page around it, which has the theme.
const look = document.head.appendChild(document.createElement('style'))
const outside = window.parent.document
const copy = () => {
  look.textContent = sessionStorage.getItem('demo-css')
  document.documentElement.dataset.theme = outside.documentElement.dataset.theme ?? ''
  document.documentElement.lang = outside.documentElement.lang
}
copy()
new MutationObserver(copy).observe(outside.documentElement, { attributes: true })
new MutationObserver(() => setTimeout(copy)).observe(outside.head, { childList: true, subtree: true, characterData: true })

mount(new URLSearchParams(location.search).has('signin') ? SignIn : Shell, { target: document.getElementById('app')! })
