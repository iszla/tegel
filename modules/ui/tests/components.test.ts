import { cleanup, fireEvent, render, screen, waitFor, within } from '@testing-library/svelte'
import userEvent from '@testing-library/user-event'
import { createRawSnippet } from 'svelte'
import { afterEach, describe, expect, it, vi } from 'vitest'
import AppShell from '../browser/ui/AppShell.svelte'
import Avatar from '../browser/ui/Avatar.svelte'
import BarList from '../browser/ui/BarList.svelte'
import BulkBar from '../browser/ui/BulkBar.svelte'
import Button from '../browser/ui/Button.svelte'
import CheckboxGroup from '../browser/ui/CheckboxGroup.svelte'
import Choice from '../browser/ui/Choice.svelte'
import ColumnChart from '../browser/ui/ColumnChart.svelte'
import Combobox from '../browser/ui/Combobox.svelte'
import Confirm from '../browser/ui/Confirm.svelte'
import CopyField from '../browser/ui/CopyField.svelte'
import Sideways from '../browser/ui/Sideways.svelte'
import DataTable, { type Column } from '../browser/ui/DataTable.svelte'
import Dialog from '../browser/ui/Dialog.svelte'
import FileDrop from '../browser/ui/FileDrop.svelte'
import FolderPicker from '../browser/ui/FolderPicker.svelte'
import FormDialog from '../browser/ui/FormDialog.svelte'
import Inbox from '../browser/ui/Inbox.svelte'
import ListItem from '../browser/ui/ListItem.svelte'
import NumberInput from '../browser/ui/NumberInput.svelte'
import Stat from '../browser/ui/Stat.svelte'
import Fact from '../browser/ui/Fact.svelte'
import Board from '../browser/ui/Board.svelte'
import Panel from '../browser/ui/Panel.svelte'
import TimelineItem from '../browser/ui/TimelineItem.svelte'
import Pager from '../browser/ui/Pager.svelte'
import PeriodNav from '../browser/ui/PeriodNav.svelte'
import SaveBar from '../browser/ui/SaveBar.svelte'
import SearchInput from '../browser/ui/SearchInput.svelte'
import SearchPalette from '../browser/ui/SearchPalette.svelte'
import SignIn from '../browser/ui/SignIn.svelte'
import SortableList from '../browser/ui/SortableList.svelte'
import UserMenu from '../browser/ui/UserMenu.svelte'
import SplitBar from '../browser/ui/SplitBar.svelte'
import SubNav from '../browser/ui/SubNav.svelte'
import Switch from '../browser/ui/Switch.svelte'
import Tabs from '../browser/ui/Tabs.svelte'
import { choose, confirm } from '../browser/ui/confirm.svelte'
import { signIn } from '../browser/ui/signin'
import FieldExample from '../demo/examples/forms/Field.svelte'
import MenuExample from '../demo/examples/actions/Menu.svelte'
import TabsExample from '../demo/examples/content/Tabs.svelte'
import LoadHarness from './Load.harness.svelte'

const html = (markup: string) => createRawSnippet(() => ({ render: () => markup }))
const text = html('<span>Text</span>')

describe('Button', () => {
  it('can’t be pressed while busy, but keeps the focus', async () => {
    const onclick = vi.fn()
    const { rerender } = render(Button, { onclick, children: text })
    const button = screen.getByRole('button')
    await userEvent.click(button)
    await rerender({ busy: true })
    await userEvent.click(button)
    expect(onclick).toHaveBeenCalledOnce()
    expect(button).toHaveFocus()
    expect(button).toHaveAttribute('aria-busy', 'true')
  })
  it('is a link with an address, and sends no form by itself', () => {
    render(Button, { href: '/x', children: text })
    expect(screen.getByRole('link')).toHaveAttribute('href', '/x')
    render(Button, { children: text })
    expect(screen.getByRole('button')).toHaveAttribute('type', 'button')
  })
})

describe('Field', () => {
  it('ties the label, the help and the error to the control', async () => {
    render(FieldExample)
    expect(screen.getByLabelText('Name')).toHaveAccessibleDescription('Shown to everybody.')
    const email = screen.getByLabelText('E-mail')
    expect(email).toBeInvalid()
    expect(email).toHaveAccessibleDescription('An address has an @ in it.')
    await userEvent.type(email, '@x.org')
    expect(email).toBeValid()
    expect(email).not.toHaveAccessibleDescription()
    expect(screen.getByLabelText('Telephone (optional)')).toBeInTheDocument()
  })
})

describe('NumberInput', () => {
  it('shows and reads numbers in the language of the page', async () => {
    document.documentElement.lang = 'sv'
    let value: number | undefined = 1234.5
    render(NumberInput, { get value() { return value }, set value(next) { value = next }, 'aria-label': 'N', max: 5000 })
    const input = screen.getByLabelText<HTMLInputElement>('N')
    await waitFor(() => expect(input.value.replace(/\s/g, ' ')).toBe('1 234,5'))
    await userEvent.clear(input)
    expect(value).toBeUndefined()
    await userEvent.type(input, '99 999,5')
    expect(value).toBe(99999.5)
    await userEvent.tab()
    expect(value).toBe(5000)
  })
  it('steps with the arrow keys and keeps what isn’t a number to be corrected', async () => {
    let value: number | undefined = 1
    render(NumberInput, { get value() { return value }, set value(next) { value = next }, 'aria-label': 'N', step: 0.1, min: 0 })
    const input = screen.getByLabelText<HTMLInputElement>('N')
    await userEvent.type(input, '{ArrowUp}{ArrowUp}')
    expect(value).toBe(1.2)
    await userEvent.clear(input)
    await userEvent.type(input, 'two')
    await userEvent.tab()
    expect(input).toHaveValue('two')
    expect(input).toBeInvalid()
    expect(input.validationMessage).toBe('Write a number.')
    expect(value).toBeUndefined()
  })
})

describe('Switch', () => {
  it('never shows a change that was refused', async () => {
    const onchange = vi.fn()
    const { rerender } = render(Switch, { checked: false, onchange, children: text })
    const input = screen.getByRole('switch')
    await userEvent.click(input)
    expect(onchange).toHaveBeenCalledWith(true)
    expect(input).not.toBeChecked()
    await rerender({ checked: true })
    expect(input).toBeChecked()
  })
})

it('Choice can show its label and help', () => {
  render(Choice, { label: 'It may', caption: true, help: 'Only you see it.', options: [{ value: 'a', label: 'A' }] })
  expect(screen.getByText('It may')).toBeInTheDocument()
  expect(screen.getByRole('radiogroup', { name: 'It may' })).toHaveAccessibleDescription('Only you see it.')
})

it('Fact is left out without a value', () => {
  const { container } = render(Fact, { label: 'Email', value: '' })
  expect(container).toHaveTextContent('')
  cleanup()
  render(Fact, { label: 'Email', value: 'a@example.com', href: 'mailto:a@example.com' })
  expect(screen.getByRole('link', { name: 'a@example.com' })).toBeInTheDocument()
})

it('Stat can lead to more', () => {
  render(Stat, { label: 'Late', value: '3', href: '/late', tone: 'bad' })
  expect(screen.getByRole('link', { name: 'Late 3' })).toHaveAttribute('href', '/late')
})

it('Choice is a group of radios', async () => {
  const onchange = vi.fn()
  render(Choice, { label: 'View', value: 'a', options: [{ value: 'a', label: 'A' }, { value: 'b', label: 'B' }], onchange })
  await userEvent.click(screen.getByRole('radio', { name: 'B' }))
  expect(onchange).toHaveBeenCalledWith('b')
  expect(screen.getByRole('radio', { name: 'B' })).toBeChecked()
})

describe('SearchInput', () => {
  it('asks when typing pauses, at once on Enter and when cleared', async () => {
    const onsearch = vi.fn()
    render(SearchInput, { onsearch, wait: 40 })
    const input = screen.getByRole('searchbox', { name: 'Search' })
    await userEvent.type(input, 'dune')
    expect(onsearch).not.toHaveBeenCalled()
    await waitFor(() => expect(onsearch).toHaveBeenCalledExactlyOnceWith('dune'))
    await userEvent.type(input, 's{Enter}')
    expect(onsearch).toHaveBeenLastCalledWith('dunes')
    await userEvent.click(screen.getByRole('button', { name: 'Clear' }))
    expect(onsearch).toHaveBeenLastCalledWith('')
    expect(input).toHaveFocus()
    await new Promise((done) => setTimeout(done, 80))
    expect(onsearch).toHaveBeenCalledTimes(3)
  })
})

describe('CopyField', () => {
  it('has several lines for a long one', () => {
    render(CopyField, { label: 'Command', value: 'one two', rows: 3 })
    expect(screen.getByRole('textbox', { name: 'Command' }).tagName).toBe('TEXTAREA')
  })
  it('copies, and says so when it can’t', async () => {
    const user = userEvent.setup()
    render(CopyField, { label: 'Key', value: 'abc' })
    await user.click(screen.getByRole('button', { name: 'Copy' }))
    expect(await navigator.clipboard.readText()).toBe('abc')
    expect(screen.getByRole('status')).toHaveTextContent('Copied')
    vi.spyOn(navigator.clipboard, 'writeText').mockRejectedValueOnce(new Error('no'))
    await user.click(screen.getByRole('button', { name: 'Copied' }))
    expect(await screen.findByText(/Couldn’t copy/)).toBeInTheDocument()
  })
})

describe('Menu', () => {
  it('goes through its items with the keyboard and closes on a choice', async () => {
    render(MenuExample)
    const button = screen.getByRole('button', { name: 'New' })
    button.focus()
    await userEvent.keyboard('{ArrowDown}')
    await waitFor(() => expect(screen.getByRole('menuitem', { name: 'List' })).toHaveFocus())
    await userEvent.keyboard('{ArrowDown}{ArrowDown}')
    expect(screen.getByRole('menuitem', { name: 'Delete everything' })).toHaveFocus()
    await userEvent.keyboard('a')
    expect(screen.getByRole('menuitem', { name: /A link/ })).toHaveFocus()
    await userEvent.keyboard('{Home}{Enter}')
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
    expect(button).toHaveFocus()
  })
  it('stays open for what is on or off', async () => {
    render(MenuExample)
    await userEvent.click(screen.getByRole('button', { name: 'Show' }))
    await userEvent.click(screen.getByRole('menuitemcheckbox', { name: 'Series' }))
    expect(screen.getByRole('menuitemcheckbox', { name: 'Series' })).toBeChecked()
    await userEvent.click(screen.getByRole('button', { name: 'Show' }))
    expect(screen.queryByRole('menu')).not.toBeInTheDocument()
  })
})

describe('Dialog', () => {
  it('closes on Escape, the cross and a press outside, unless it may not', async () => {
    const onclose = vi.fn()
    const mayclose = vi.fn(() => false)
    const { rerender } = render(Dialog, { open: true, title: 'Note', mayclose, onclose, children: text })
    const dialog = screen.getByRole('dialog', { name: 'Note' })
    await fireEvent.keyDown(dialog, { key: 'Escape' })
    await userEvent.click(screen.getByRole('button', { name: 'Close' }))
    await fireEvent.pointerDown(dialog)
    expect(mayclose).toHaveBeenCalledTimes(3)
    expect(onclose).not.toHaveBeenCalled()
    await rerender({ mayclose: undefined })
    await fireEvent.keyDown(dialog, { key: 'Escape' })
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
    expect(onclose).toHaveBeenCalledOnce()
  })
})

it('Dialog gives the focus back, although its element is gone by then', async () => {
  document.body.append(Object.assign(document.createElement('button'), { id: 'before' }))
  const before = document.getElementById('before')!
  before.focus()
  const { rerender } = render(Dialog, { open: true, title: 'Note', children: text })
  expect(before).not.toHaveFocus()
  await rerender({ open: false })
  expect(before).toHaveFocus()
  before.remove()
})

describe('FormDialog', () => {
  it('stays open and says why when saving fails', async () => {
    const onsave = vi.fn(async (form: FormData) => { if (form.get('name') === 'x') throw new Error('Taken') })
    render(FormDialog, { open: true, title: 'New', onsave, children: html('<input name="name" aria-label="Name">') })
    await userEvent.type(screen.getByLabelText('Name'), 'x{Enter}')
    expect(await screen.findByRole('alert')).toHaveTextContent('Taken')
    await userEvent.type(screen.getByLabelText('Name'), 'y')
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })
  it('can’t be sent twice or closed while it saves', async () => {
    let finish = () => {}
    const onsave = vi.fn(() => new Promise<void>((done) => { finish = done }))
    render(FormDialog, { open: true, title: 'New', onsave, children: text })
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await userEvent.click(screen.getByRole('button', { name: 'Save' }))
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(onsave).toHaveBeenCalledOnce()
    expect(screen.getByRole('dialog')).toBeInTheDocument()
    finish()
    await waitFor(() => expect(screen.queryByRole('dialog')).not.toBeInTheDocument())
  })
})

it('FormDialog has room for more buttons, which don’t save', async () => {
  const onsave = vi.fn()
  render(FormDialog, { open: true, title: 'Edit', onsave, children: text, extra: html('<button type="button">Delete</button>') })
  await userEvent.click(screen.getByRole('button', { name: 'Delete' }))
  expect(onsave).not.toHaveBeenCalled()
  expect(screen.getByRole('dialog')).toBeInTheDocument()
})

describe('Confirm', () => {
  it('answers with the button that was pressed, and no when it is closed', async () => {
    render(Confirm)
    const first = confirm({ title: 'Delete it?', action: 'Delete', danger: true })
    await userEvent.click(await screen.findByRole('button', { name: 'Delete' }))
    expect(await first).toBe(true)
    const second = confirm({ title: 'Sure?' })
    await fireEvent.keyDown(await screen.findByRole('dialog', { name: 'Sure?' }), { key: 'Escape' })
    expect(await second).toBe(false)
  })
  it('asks a question with several answers, and has none when it is closed', async () => {
    render(Confirm)
    const answers = [{ value: 'keep', label: 'Only forget it' }, { value: 'drop', label: 'Delete the files too', variant: 'danger' as const }]
    const first = choose({ title: 'Remove it?', answers })
    await userEvent.click(await screen.findByRole('button', { name: 'Delete the files too' }))
    expect(await first).toBe('drop')
    const second = choose({ title: 'Remove it?', answers })
    await userEvent.click(await screen.findByRole('button', { name: 'Cancel' }))
    expect(await second).toBeUndefined()
  })
})

describe('Tabs', () => {
  it('has one tab in reach, and arrow keys to the others', async () => {
    render(TabsExample)
    const about = screen.getByRole('tab', { name: 'About' })
    about.focus()
    await userEvent.keyboard('{ArrowLeft}')
    expect(screen.getByRole('tab', { name: 'Files' })).toHaveFocus()
    expect(screen.getByRole('tabpanel', { name: 'Files' })).toHaveTextContent('“files”')
    expect(about).toHaveAttribute('tabindex', '-1')
    expect(screen.getByRole('link', { name: 'These are links' })).toHaveAttribute('aria-current', 'page')
  })
})

it('Tabs brings the current one into view', () => {
  const wide = vi.spyOn(Element.prototype, 'getBoundingClientRect').mockImplementation(function (this: Element) {
    return (this.matches('[aria-current]') ? { left: 500, width: 80 } : { left: 0, width: 300 }) as DOMRect
  })
  render(Tabs, { label: 'Pages', value: 'b', items: [{ value: 'a', label: 'A', href: '/a' }, { value: 'b', label: 'B', href: '/b' }] })
  expect(screen.getByRole('navigation').scrollLeft).toBe(390)
  wide.mockRestore()
})

it('AppShell says what its counts are, and shows on the menu’s button that something is wrong', () => {
  render(AppShell, { brand: text, children: text, path: '/', groups: [{ items: [
    { href: '/', label: 'Books', count: 3, about: '3 new books' }, { href: '/system', label: 'System', count: 2, tone: 'bad', about: '2 problems' }, { href: '/log', label: 'Log', count: 0, tone: 'bad' },
  ] }] })
  expect(screen.getByRole('link', { name: 'Books 3 new books' })).toBeInTheDocument()
  expect(screen.getByRole('button', { name: 'Menu, 2 problems' })).toHaveTextContent('2')
})

it('BarList tells the format which one it writes', () => {
  render(BarList, { label: 'Authors', items: [{ name: 'Ann', value: 3 }], format: (value: number, { name }: { name: string }) => `${value} by ${name}` })
  expect(screen.getByText('3 by Ann')).toBeInTheDocument()
})

describe('Combobox', () => {
  it('replaces what is chosen when somebody clicks and types', async () => {
    render(Combobox, { options: ['Crime', 'Fantasy'], 'aria-label': 'Genre', value: 'Crime' })
    const input = screen.getByRole<HTMLInputElement>('combobox', { name: 'Genre' })
    await userEvent.click(input)
    await userEvent.keyboard('fan{Enter}')
    expect(input).toHaveValue('Fantasy')
    // Another click puts the cursor in the text.
    await userEvent.click(input)
    await userEvent.click(input)
    expect(input.selectionStart).toBe(input.selectionEnd)
  })
  const options = [{ value: '1', label: 'Tove Jansson' }, { value: '2', label: 'Terry Pratchett' }]
  it('takes one of its suggestions and nothing else', async () => {
    const onchange = vi.fn()
    render(Combobox, { options, 'aria-label': 'Author', onchange, value: '1' })
    const input = screen.getByRole('combobox', { name: 'Author' })
    expect(input).toHaveValue('Tove Jansson')
    await userEvent.clear(input)
    await userEvent.type(input, 'pratch{Enter}')
    expect(onchange).toHaveBeenLastCalledWith('2')
    expect(input).toHaveValue('Terry Pratchett')
    await userEvent.type(input, 'zzz')
    expect(screen.getByRole('status')).toHaveTextContent('No matches')
    await userEvent.tab()
    expect(input).toHaveValue('Terry Pratchett')
    await userEvent.clear(input)
    await userEvent.tab()
    expect(onchange).toHaveBeenLastCalledWith('')
  })
  it('goes through them with the arrow keys, and Escape closes only the list', async () => {
    render(Combobox, { options, 'aria-label': 'Author' })
    const input = screen.getByRole('combobox')
    input.focus()
    await userEvent.keyboard('{ArrowDown}{ArrowUp}')
    expect(screen.getAllByRole('option')[1]).toHaveAttribute('id', input.getAttribute('aria-activedescendant'))
    const event = new KeyboardEvent('keydown', { key: 'Escape', cancelable: true, bubbles: true })
    input.dispatchEvent(event)
    expect(event.defaultPrevented).toBe(true)
    await waitFor(() => expect(screen.queryByRole('listbox')).not.toBeInTheDocument())
  })
  it('takes any text when it is free', async () => {
    const onchange = vi.fn()
    render(Combobox, { options: ['Crime'], free: true, 'aria-label': 'Genre', onchange })
    await userEvent.type(screen.getByRole('combobox'), 'Cr')
    await userEvent.keyboard('{Enter}')
    expect(onchange).toHaveBeenLastCalledWith('Cr')
    await userEvent.keyboard('{ArrowDown}{ArrowDown}{Enter}')
    expect(onchange).toHaveBeenLastCalledWith('Crime')
  })
  it('forgets an older answer from the server', async () => {
    const search = vi.fn((text: string) => new Promise<string[]>((done) => setTimeout(() => done([`for ${text}`]), text === 'a' ? 60 : 5)))
    render(Combobox, { search, wait: 0, 'aria-label': 'City' })
    await userEvent.type(screen.getByRole('combobox'), 'a')
    await waitFor(() => expect(search).toHaveBeenCalledWith('a'))
    await userEvent.type(screen.getByRole('combobox'), 'b')
    expect(await screen.findByRole('option', { name: 'for ab' })).toBeInTheDocument()
    await new Promise((done) => setTimeout(done, 80))
    expect(screen.queryByRole('option', { name: 'for a' })).not.toBeInTheDocument()
  })
})

describe('DataTable', () => {
  interface Row { id: number; title: string; pages?: number }
  const rows: Row[] = [{ id: 1, title: 'Ösp', pages: 90 }, { id: 2, title: 'Emma', pages: 1200 }, { id: 3, title: 'Zorn', pages: undefined }]
  const columns: Column<Row>[] = [{ key: 'title', label: 'Title', always: true }, { key: 'pages', label: 'Pages', end: true }]
  const props = { label: 'Books', rows, columns, key: (row: Row) => row.id }
  const titles = () => screen.getAllByRole('row').slice(1).map((row) => within(row).getAllByRole('cell').find((cell) => cell.dataset.label === 'Title')!.textContent)

  it('sorts as the language does, with empty values last both ways', async () => {
    document.documentElement.lang = 'sv'
    render(DataTable<Row>, { ...props })
    await userEvent.click(screen.getByRole('button', { name: 'Title' }))
    await waitFor(() => expect(titles()).toEqual(['Emma', 'Zorn', 'Ösp']))
    await userEvent.click(screen.getByRole('button', { name: 'Pages' }))
    expect(titles()).toEqual(['Ösp', 'Emma', 'Zorn'])
    await userEvent.click(screen.getByRole('button', { name: 'Pages' }))
    expect(titles()).toEqual(['Emma', 'Ösp', 'Zorn'])
    expect(screen.getByRole('columnheader', { name: 'Pages' })).toHaveAttribute('aria-sort', 'descending')
  })
  it('leaves the order to the server when it is asked', async () => {
    const onsort = vi.fn()
    render(DataTable<Row>, { ...props, onsort })
    await userEvent.click(screen.getByRole('button', { name: 'Pages' }))
    expect(onsort).toHaveBeenCalledWith({ by: 'pages', desc: false })
    expect(titles()).toEqual(['Ösp', 'Emma', 'Zorn'])
  })
  it('selects rows, on every page, and forgets those that are gone', async () => {
    let selected: (string | number)[] = [99]
    render(DataTable<Row>, { ...props, selectable: true, size: 2, get selected() { return selected }, set selected(next) { selected = next } })
    await userEvent.click(screen.getByRole('checkbox', { name: 'Select Emma' }))
    expect(selected).toEqual([2])
    await userEvent.click(within(screen.getByRole('table')).getByRole('checkbox', { name: 'Select all' }))
    expect(selected).toEqual([1, 2, 3])
    await userEvent.click(screen.getByRole('button', { name: 'Next' }))
    expect(titles()).toEqual(['Zorn'])
  })
  it('opens a row, hides a column and says when there is nothing', async () => {
    const view = render(DataTable<Row>, { ...props, choose: true, more: html('<i>More</i>') })
    const open = screen.getByRole('button', { name: 'Details of Emma' })
    await userEvent.click(open)
    expect(open).toHaveAttribute('aria-expanded', 'true')
    expect(screen.getByText('More')).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Columns' }))
    await userEvent.click(screen.getByRole('menuitemcheckbox', { name: 'Pages' }))
    expect(screen.queryByRole('columnheader', { name: 'Pages' })).not.toBeInTheDocument()
    await view.rerender({ rows: [] })
    expect(screen.getByText('Nothing here yet')).toBeInTheDocument()
  })
  it('makes a row a link to its page', () => {
    render(DataTable<Row>, { ...props, selectable: true, href: (row: Row) => (row.pages ? `/books/${row.id}` : undefined) })
    expect(screen.getByRole('link', { name: 'Emma' })).toHaveAttribute('href', '/books/2')
    expect(screen.getAllByRole('link')).toHaveLength(2)
    expect(screen.getByRole('checkbox', { name: 'Select Zorn' })).toBeInTheDocument()
  })
  it('shows another text than what it sorts by, and the largest first when asked', async () => {
    render(DataTable<Row>, { ...props, columns: [columns[0], { ...columns[1], text: (row: Row) => (row.pages ? `${row.pages} p.` : '—'), desc: true }] })
    expect(screen.getByRole('cell', { name: '1200 p.' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Pages' }))
    expect(titles()).toEqual(['Emma', 'Ösp', 'Zorn'])
    await userEvent.click(screen.getByRole('button', { name: 'Pages' }))
    expect(titles()).toEqual(['Ösp', 'Emma', 'Zorn'])
  })
  it('has no menu for sorting when nothing can be sorted by', () => {
    const view = render(DataTable<Row>, { ...props })
    expect(screen.getByRole('button', { name: 'Sort by' })).toBeTruthy()
    view.unmount()
    render(DataTable<Row>, { ...props, columns: columns.map((column) => ({ ...column, unsortable: true })) })
    expect(screen.queryByRole('button', { name: 'Sort by' })).toBeNull()
  })
  it('names a column of buttons only for a screen reader', () => {
    render(DataTable<Row>, { ...props, columns: [columns[0], { key: 'edit', label: 'Actions', bare: true, text: () => 'Edit' }] })
    expect(screen.getByText('Actions')).toHaveClass('ui-hidden')
    expect(screen.queryByRole('button', { name: 'Actions' })).not.toBeInTheDocument()
    expect(screen.getAllByText('Edit')[0]).not.toHaveAttribute('data-label')
  })
  it('when wide, keeps a copy of its headings that only the mouse can use', async () => {
    render(DataTable<Row>, { ...props, wide: true, selectable: true, columns: [{ ...columns[0], width: 20 }, columns[1]] })
    expect(screen.getAllByRole('columnheader', { name: 'Pages' })).toHaveLength(1)
    expect(screen.getByRole('table')).toHaveStyle({ minWidth: '32.75rem' })
    expect(screen.queryByRole('button', { name: 'Sort by' })).not.toBeInTheDocument()
    const copy = document.querySelector<HTMLElement>('[aria-hidden="true"] thead')!
    for (const part of copy.querySelectorAll('button, input')) expect(part).toHaveAttribute('tabindex', '-1')
    await userEvent.click(within(copy).getByText('Pages'))
    expect(titles()).toEqual(['Ösp', 'Emma', 'Zorn'])
    expect(screen.getByRole('columnheader', { name: 'Pages' })).toHaveAttribute('aria-sort', 'ascending')
    expect(copy.contains(document.activeElement)).toBe(false)
  })
  it('can’t select all of it while there are more rows elsewhere', async () => {
    const view = render(DataTable<Row>, { ...props, selectable: true, partial: true })
    const all = within(screen.getByRole('table')).getByRole('checkbox', { name: 'Select all' })
    expect(all).toBeDisabled()
    expect(all.closest('th')).toHaveAttribute('title', 'Load all rows to select them all')
    await view.rerender({ partial: false })
    expect(all).toBeEnabled()
  })
  it('goes back to the columns it began with', async () => {
    render(DataTable<Row>, { ...props, choose: true, hidden: [], hiddenFirst: ['pages'] })
    await userEvent.click(screen.getByRole('button', { name: 'Columns' }))
    await userEvent.click(screen.getByRole('menuitem', { name: 'Reset' }))
    expect(screen.queryByRole('columnheader', { name: 'Pages' })).not.toBeInTheDocument()
  })
})

describe('Sideways', () => {
  function scroller(view: number, content: number) {
    const element = document.createElement('div')
    element.id = 'scroller'
    Object.defineProperties(element, { clientWidth: { value: view }, scrollWidth: { value: content } })
    document.body.append(element)
    return element
  }
  afterEach(() => document.getElementById('scroller')?.remove())

  it('is only there for something too wide', () => {
    scroller(1000, 1000)
    render(Sideways, { controls: 'scroller' })
    expect(screen.queryByRole('scrollbar')).not.toBeInTheDocument()
  })
  it('follows what it scrolls, and scrolls it with the keyboard', async () => {
    const element = scroller(500, 1500)
    render(Sideways, { controls: 'scroller' })
    const thumb = await screen.findByRole('scrollbar', { name: 'Scroll the table sideways' })
    element.scrollLeft = 500
    element.dispatchEvent(new Event('scroll'))
    await waitFor(() => expect(thumb).toHaveAttribute('aria-valuenow', '50'))
    thumb.focus()
    await userEvent.keyboard('{ArrowRight}')
    expect(element.scrollLeft).toBe(580)
    await userEvent.keyboard('{End}')
    expect(element.scrollLeft).toBe(1000)
  })
})

it('Pager stops at both ends', async () => {
  render(Pager, { total: 120, size: 50 })
  expect(screen.getByRole('status')).toHaveTextContent('1 to 50 of 120')
  const next = screen.getByRole('button', { name: 'Next' })
  for (let i = 0; i < 4; i++) await userEvent.click(next)
  expect(screen.getByRole('status')).toHaveTextContent('101 to 120 of 120')
  expect(next).toHaveAttribute('aria-disabled', 'true')
})

it('BulkBar and SaveBar are there only when there is something to do', async () => {
  const bulk = render(BulkBar, { count: 0, onclear: vi.fn(), children: text })
  expect(screen.queryByRole('group')).not.toBeInTheDocument()
  await bulk.rerender({ count: 2 })
  expect(screen.getByRole('group')).toHaveTextContent('2 selected')
  const onsave = vi.fn()
  const save = render(SaveBar, { dirty: false, onsave })
  expect(screen.queryByRole('button', { name: 'Save' })).not.toBeInTheDocument()
  await save.rerender({ dirty: true, error: 'No' })
  await userEvent.click(screen.getByRole('button', { name: 'Save' }))
  expect(onsave).toHaveBeenCalledOnce()
  expect(screen.getByRole('alert')).toHaveTextContent('No')
})

it('PeriodNav goes no further than it may', async () => {
  const onchange = vi.fn()
  render(PeriodNav, { kind: 'week', value: '2026-12-26', max: '2026-12-30', onchange })
  expect(screen.getByRole('group')).toHaveTextContent('Week 52, 2026')
  await userEvent.click(screen.getByRole('button', { name: 'Next' }))
  expect(onchange).toHaveBeenLastCalledWith('2026-12-28')
  await userEvent.click(screen.getByRole('button', { name: 'Next' }))
  expect(onchange).toHaveBeenCalledOnce()
})

it('SortableList moves a row with the keyboard, and Escape puts it back', async () => {
  const onreorder = vi.fn()
  render(SortableList, { items: ['a', 'b', 'c'], key: (item: string) => item, name: (item: string) => item, onreorder, children: text } as never)
  screen.getByRole('button', { name: 'Move a' }).focus()
  await userEvent.keyboard('{Enter}{ArrowDown}{Escape}')
  expect(onreorder).not.toHaveBeenCalled()
  await userEvent.keyboard('{Enter}{ArrowDown}{Enter}')
  expect(onreorder).toHaveBeenCalledWith(['b', 'a', 'c'])
})

it('FileDrop refuses what it can’t take, with the reason', async () => {
  const onfiles = vi.fn()
  render(FileDrop, { onfiles, accept: '.epub,image/*', max: 3, multiple: true })
  const file = (name: string, size = 1, type = '') => new File(['x'.repeat(size)], name, { type })
  await fireEvent.drop(screen.getByRole('group'), { dataTransfer: { types: ['Files'], files: [file('a.EPUB'), file('b.png', 1, 'image/png'), file('c.txt'), file('d.epub', 9)] } })
  expect(onfiles.mock.calls[0][0].map((f: File) => f.name)).toEqual(['a.EPUB', 'b.png'])
  expect(screen.getByRole('alert')).toHaveTextContent(/c\.txt is not a type.*d\.epub is larger/)
})

it('SearchInput searches for the same text again after something else emptied it', async () => {
  const onsearch = vi.fn()
  const view = render(SearchInput, { value: '', onsearch, wait: 1 })
  await userEvent.type(screen.getByRole('searchbox'), 'dune{Enter}')
  expect(onsearch).toHaveBeenCalledWith('dune')
  await view.rerender({ value: '' })
  onsearch.mockClear()
  await userEvent.type(screen.getByRole('searchbox'), 'dune{Enter}')
  expect(onsearch).toHaveBeenCalledWith('dune')
})

describe('SearchPalette', () => {
  it('opens the first hit when Enter comes before it', async () => {
    const run = vi.fn()
    render(SearchPalette, { open: true, wait: 20, search: (what: string) => (what === 'dune' ? [{ label: 'Dune', run }] : []) })
    await userEvent.type(screen.getByRole('combobox', { name: 'Search' }), 'dune{Enter}')
    await waitFor(() => expect(run).toHaveBeenCalledOnce())
  })
  it('has a picture beside a hit', async () => {
    render(SearchPalette, { open: true, search: () => [{ label: 'Dune', icon: 'search' as const }], picture: html('<i>Cover</i>') })
    expect(await screen.findByRole('option', { name: 'Cover Dune' })).toBeInTheDocument()
  })
  it('follows the chosen hit and forgets an older answer', async () => {
    const run = vi.fn()
    const search = vi.fn((what: string) => new Promise<{ label: string; run: () => void }[]>((done) => setTimeout(() => done([{ label: 'First', run: vi.fn() }, { label: `Hit ${what}`, run }]), what === 'd' ? 60 : 1)))
    render(SearchPalette, { open: true, search, wait: 0 })
    const input = screen.getByRole('combobox', { name: 'Search' })
    await userEvent.type(input, 'd')
    await waitFor(() => expect(search).toHaveBeenCalledWith('d'))
    await userEvent.type(input, 'u')
    await screen.findByRole('option', { name: 'Hit du' })
    await new Promise((done) => setTimeout(done, 80))
    expect(screen.queryByRole('option', { name: 'Hit d' })).not.toBeInTheDocument()
    await userEvent.keyboard('{ArrowDown}{Enter}')
    await waitFor(() => expect(run).toHaveBeenCalledOnce())
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument()
  })
})

it('ColumnChart always has its numbers as a table', async () => {
  render(ColumnChart, { label: 'Read', series: ['EPUB', 'CBZ'], data: [{ name: 'Jan', title: 'January', values: [2, 1] }] })
  expect(within(screen.getByRole('table', { name: 'Read' })).getByRole('row', { name: 'January 2 1' })).toBeInTheDocument()
  await userEvent.click(screen.getByRole('button', { name: 'Show as table' }))
  expect(screen.getAllByRole('table')).toHaveLength(1)
})

it('Avatar has the initials when there is no picture', async () => {
  const { container } = render(Avatar, { name: 'Selma Ottilia Lagerlöf', src: '/none' })
  await fireEvent.error(container.querySelector('img')!)
  expect(container).toHaveTextContent('SL')
})

describe('Load and Action', () => {
  it('drops an older answer, and keeps the data when a later try fails', async () => {
    const answers = new Map<number, (value: string) => void>()
    const fetch = (id: number) => (id === 3 ? Promise.reject(new Error('Down')) : new Promise<string>((done) => answers.set(id, done)))
    const { container, rerender } = render(LoadHarness, { fetch, id: 1 })
    await rerender({ id: 2 })
    answers.get(2)!('two')
    answers.get(1)!('one')
    await waitFor(() => expect(container.querySelector('p')).toHaveTextContent('still two -'))
    await rerender({ id: 3 })
    await waitFor(() => expect(container.querySelector('p')).toHaveTextContent('still two Down'))
  })
  it('does one thing at a time and keeps why it failed', async () => {
    const action = vi.fn(async () => { throw new Error('No') })
    render(LoadHarness, { fetch: async () => '', id: 1, action })
    await userEvent.dblClick(screen.getByRole('button'))
    await waitFor(() => expect(screen.getByRole('button')).toHaveTextContent('idle No'))
  })
})

it('UserMenu lets the reader choose light or dark, unless the service is always one', async () => {
  const { rerender } = render(UserMenu, { name: 'Tove Jansson', onsignout: () => {} })
  await userEvent.click(screen.getByRole('button', { name: 'Tove Jansson' }))
  expect(screen.getAllByRole('menuitemcheckbox', { hidden: true })).toHaveLength(3)
  await rerender({ fixed: true })
  expect(screen.queryAllByRole('menuitemcheckbox', { hidden: true })).toHaveLength(0)
  expect(screen.getByRole('menuitem', { name: 'Sign out', hidden: true })).toBeInTheDocument()
})

describe('CheckboxGroup', () => {
  it('adds and removes what is ticked, and keeps a value it has no box for', async () => {
    let value = ['hevc', 'mpeg2']
    render(CheckboxGroup, { label: 'Leave alone', options: [{ value: 'hevc', label: 'HEVC' }, { value: 'av1', label: 'AV1' }], get value() { return value }, set value(next) { value = next } })
    expect(screen.getByRole('group', { name: 'Leave alone' })).toBeInTheDocument()
    await userEvent.click(screen.getByLabelText('AV1'))
    expect(value).toEqual(['hevc', 'mpeg2', 'av1'])
  })
})

describe('SplitBar', () => {
  it('says its parts, leaves out empty ones, and leaves room up to the total', () => {
    const { container } = render(SplitBar, { label: 'Files', total: 10, parts: [{ name: 'Fine', value: 3 }, { name: 'Odd', value: 0 }, { name: 'New', value: 2 }] })
    expect(screen.getByRole('img', { name: 'Files: Fine 3, Odd 0, New 2' })).toBeInTheDocument()
    expect([...container.querySelectorAll<HTMLElement>('.ui-split > span')].map((part) => part.style.flexGrow)).toEqual(['3', '2', '5'])
  })
  it('is hidden without a label', () => {
    const { container } = render(SplitBar, { parts: [{ name: 'Fine', value: 3 }] })
    expect(container.querySelector('.ui-split')).toHaveAttribute('aria-hidden', 'true')
  })
})

describe('FolderPicker', () => {
  const tree: Record<string, string[]> = { '/media': ['/media/Films', '/media/TV'], '/media/TV': ['/media/TV/Show'], '/media/TV/Show': [] }
  const folders = async (path: string) => { if (!tree[path]) throw new Error('No such folder'); return tree[path] }

  it('walks down and back up, but not above the root', async () => {
    const onpick = vi.fn()
    render(FolderPicker, { open: true, title: 'Choose', root: '/media', folders, onpick })
    expect(screen.getByRole('button', { name: 'Open a folder to choose it' })).toBeDisabled()
    await userEvent.click(await screen.findByRole('button', { name: 'TV' }))
    await userEvent.click(await screen.findByRole('button', { name: 'Show' }))
    expect(await screen.findByText('There are no folders in here.')).toBeInTheDocument()
    await userEvent.click(within(screen.getByRole('navigation')).getByRole('button', { name: 'TV' }))
    await userEvent.click(screen.getByRole('button', { name: 'Choose TV' }))
    expect(onpick).toHaveBeenCalledExactlyOnceWith('/media/TV')
    expect(screen.queryByRole('dialog')).toBeNull()
  })
  it('begins where it is told, and gets out of a folder that is gone', async () => {
    render(FolderPicker, { open: true, title: 'Choose', root: '/media', start: '/media/Old', folders, onpick: () => {} })
    expect(await screen.findByRole('alert')).toHaveTextContent('No such folder')
    await userEvent.click(screen.getByRole('button', { name: '/media' }))
    expect(await screen.findByRole('button', { name: 'Films' })).toBeInTheDocument()
    expect(screen.queryByRole('alert')).toBeNull()
  })
  it('does not send a form it stands in when Enter is pressed in the filter', async () => {
    const form = document.body.appendChild(document.createElement('form'))
    const sent = vi.fn((event: Event) => event.preventDefault())
    form.addEventListener('submit', sent)
    form.append(document.createElement('button'))
    render(FolderPicker, { target: form, props: { open: true, title: 'Choose', root: '/media', folders, onpick: () => {} } })
    await userEvent.type(screen.getByRole('searchbox'), 'fil{Enter}')
    expect(screen.getByRole('button', { name: 'Films' })).toBeInTheDocument()
    expect(screen.queryByRole('button', { name: 'TV' })).toBeNull()
    expect(sent).not.toHaveBeenCalled()
    form.remove()
  })
})

describe('AppShell', () => {
  it('names its groups of pages, and has the version in the menu too', async () => {
    render(AppShell, { brand: text, groups: [{ items: [{ href: '/', label: 'Home' }] }, { label: 'Manage', items: [{ href: '/users', label: 'Users' }] }], path: '/users', version: 'v1.2.0', children: text })
    expect(within(screen.getByRole('group', { name: 'Manage' })).getByRole('link')).toHaveTextContent('Users')
    expect(screen.getAllByRole('group')).toHaveLength(1)
    await userEvent.click(screen.getByRole('button', { name: 'Menu' }))
    expect(screen.getByRole('dialog')).toHaveTextContent('Version 1.2.0')
  })
})

describe('SignIn', () => {
  it('gives the name and password, and says why it failed', async () => {
    const onsignin = vi.fn(async () => { throw new Error('Wrong username or password.') })
    render(SignIn, { onsignin })
    expect(screen.getByLabelText('Username')).toHaveFocus()
    await userEvent.type(screen.getByLabelText('Username'), 'tove')
    await userEvent.type(screen.getByLabelText('Password'), 'secret{Enter}')
    expect(onsignin).toHaveBeenCalledExactlyOnceWith({ username: 'tove', password: 'secret' })
    expect(await screen.findByRole('alert')).toHaveTextContent('Wrong username or password.')
  })
  it('makes the first account with a new password', () => {
    render(SignIn, { first: true, onsignin: () => {} })
    expect(screen.getByLabelText(/^Password/)).toHaveAttribute('autocomplete', 'new-password')
    expect(screen.getByLabelText(/^Password/)).toHaveAttribute('minlength', '8')
    expect(screen.getByRole('button', { name: 'Create account' })).toBeInTheDocument()
  })
  it('has only the way to the provider without onsignin', () => {
    render(SignIn, { provider: { name: 'grind', href: '/auth/login' } })
    expect(screen.getByRole('link', { name: 'Sign in with grind' })).toHaveAttribute('href', '/auth/login')
    expect(screen.queryByLabelText('Password')).toBeNull()
  })
})

it('BarList says more about a bar when there is more', () => {
  render(BarList, { label: 'Authors', items: [{ name: 'Tove', value: 3, note: '2 finished' }, { name: 'Ursula', value: 1 }] })
  const [first, second] = within(screen.getByRole('list', { name: 'Authors' })).getAllByRole('listitem')
  expect(first).toHaveTextContent(/Tove\s*3\s*2 finished/)
  expect(second.querySelector('.ui-bars-note')).toBeNull()
})

describe('signIn', () => {
  afterEach(() => vi.unstubAllGlobals())
  const answer = (status: number, body?: object) => vi.stubGlobal('fetch', vi.fn(async () => new Response(body && JSON.stringify(body), { status })))
  const who = { username: 'tove', password: 'secret' }

  it('is done when the server says yes', async () => {
    answer(204)
    await expect(signIn(who)).resolves.toBeUndefined()
    expect(fetch).toHaveBeenCalledWith('/auth/login', expect.objectContaining({ method: 'POST', body: JSON.stringify(who) }))
  })
  it('says what went wrong', async () => {
    answer(401)
    await expect(signIn(who)).rejects.toThrow('Wrong username or password.')
    answer(429)
    await expect(signIn(who)).rejects.toThrow('Too many tries. Wait a moment and try again.')
    answer(500)
    await expect(signIn(who)).rejects.toThrow('Signing in didn’t work (500). Try again.')
    vi.stubGlobal('fetch', vi.fn(async () => { throw new TypeError('Failed to fetch') }))
    await expect(signIn(who)).rejects.toThrow('The server can’t be reached. Try again.')
  })
})

describe('ListItem', () => {
  it('leads somewhere, with what is beside the name out of the link', () => {
    render(ListItem, { title: 'Kobo', href: '/devices/1', sub: ['Seen today', undefined, false, '112 books'], after: html('<button>Remove</button>') })
    expect(screen.getByRole('link')).toHaveTextContent(/^Kobo$/)
    expect(screen.getByText('112 books').parentElement!.children).toHaveLength(2)
    expect(within(screen.getByRole('link')).queryByRole('button')).toBeNull()
  })
  it('is a button when it does something, and neither when it doesn’t', async () => {
    const onclick = vi.fn()
    const { unmount } = render(ListItem, { title: 'Kobo', onclick })
    await userEvent.click(screen.getByRole('button', { name: 'Kobo' }))
    expect(onclick).toHaveBeenCalledOnce()
    unmount()
    render(ListItem, { title: 'Kobo' })
    expect(screen.queryByRole('button')).toBeNull()
  })
})

it('SubNav marks the part that is shown, and names the groups', () => {
  render(SubNav, { label: 'Settings', path: '/settings/sizes/3', children: text, groups: [{ items: [{ href: '/settings', label: 'General' }] }, { label: 'Tasks', items: [{ href: '/settings/sizes', label: 'Sizes' }] }] })
  const group = screen.getByRole('group', { name: 'Tasks' })
  expect(within(group).getByRole('link')).toHaveAttribute('aria-current', 'page')
  expect(screen.getByRole('link', { name: 'General' })).not.toHaveAttribute('aria-current')
})

describe('Inbox', () => {
  it('says how much is unread, and asks for the notes when it is opened', async () => {
    const [onopen, onpick, onreadall] = [vi.fn(), vi.fn(), vi.fn()]
    const { rerender } = render(Inbox, { unread: 120, onopen, onpick, onreadall })
    const bell = screen.getByRole('button', { name: 'Notifications, 120 unread' })
    expect(bell).toHaveTextContent('99+')
    expect(onopen).not.toHaveBeenCalled()
    await userEvent.click(bell)
    expect(onopen).toHaveBeenCalledOnce()
    expect(screen.getByRole('status')).toHaveTextContent('Loading…')
    const notes = [{ id: '1', title: 'Call them', href: '#call', unread: true }, { id: '2', title: 'Gone' }]
    await rerender({ notes })
    await userEvent.click(screen.getByRole('button', { name: 'Mark all as read' }))
    expect(onreadall).toHaveBeenCalledOnce()
    expect(screen.getByRole('button', { name: 'Gone' })).toBeInTheDocument()
    await userEvent.click(screen.getByRole('link', { name: /^Call them/ }))
    expect(onpick).toHaveBeenCalledWith(notes[0])
    await waitFor(() => expect(screen.queryByRole('dialog')).toBeNull())
  })
  it('says that there is nothing', async () => {
    render(Inbox, { notes: [] })
    await userEvent.click(screen.getByRole('button', { name: 'Notifications' }))
    expect(screen.getByRole('status')).toHaveTextContent('Nothing yet.')
  })
})

it('AppShell marks nothing at the bottom for a page that is only in the menu', () => {
  render(AppShell, { brand: text, children: text, path: '/settings', groups: [{ items: [{ href: '/', label: 'Home' }, { href: '/settings', label: 'Settings' }] }], dock: [{ href: '/', label: 'Home' }] })
  expect(within(screen.getByRole('navigation', { name: 'Pages' })).getByRole('link')).not.toHaveAttribute('aria-current')
})

it('AppShell can have pages at the bottom of a phone, and a menu beside the name', () => {
  render(AppShell, { brand: text, switcher: html('<button>Another</button>'), more: html('<a href="/x">Saved</a>'), children: text, path: '/users/5', groups: [], dock: [{ href: '/', label: 'Home' }, { href: '/users', label: 'Users', count: 3 }] })
  const dock = screen.getByRole('navigation', { name: 'Pages' })
  expect(within(dock).getByRole('link', { name: 'Users 3' })).toHaveAttribute('aria-current', 'page')
  expect(screen.getAllByRole('button', { name: 'Another' })[0].closest('a')).toBeNull()
  expect(screen.getByRole('link', { name: 'Saved' })).toBeInTheDocument()
})

describe('Board', () => {
  type Card = { id: string; at: string; who: string }
  const cards: Card[] = [{ id: 'emma', at: 'wanted', who: 'maja' }, { id: 'dracula', at: 'read', who: 'olle' }]
  const board = {
    label: 'Books', items: cards, key: (c: Card) => c.id, column: (c: Card) => c.at, href: (c: Card) => `/books/${c.id}`,
    columns: [{ id: 'wanted', name: 'Wanted' }, { id: 'read', name: 'Read' }, { id: 'lost', name: 'Lost', fixed: true }],
    children: createRawSnippet((card: () => Card) => ({ render: () => `<b>${card().id}</b>` })),
  }
  const cell = (name: string) => screen.getByRole('list', { name })
  const drag = async (card: string, to: Element) => {
    await fireEvent.dragStart(screen.getByRole('link', { name: card }))
    await fireEvent.dragOver(to)
    await fireEvent.drop(to)
  }

  it('has each card in its column, as a link', () => {
    render(Board<Card>, board)
    expect(within(cell('Wanted 1')).getByRole('link', { name: 'emma' })).toHaveAttribute('href', '/books/emma')
    expect(within(cell('Read 1')).getByRole('link', { name: 'dracula' })).toHaveAttribute('draggable', 'false')
  })
  it('says where a card is dropped, but not in its own column or one that takes none', async () => {
    const onmove = vi.fn()
    render(Board<Card>, { ...board, onmove, zones: [{ id: 'given', name: 'Give away' }] })
    await drag('emma', cell('Wanted 1'))
    await drag('emma', cell('Lost 0'))
    expect(onmove).not.toHaveBeenCalled()
    await drag('emma', cell('Read 1'))
    expect(onmove).toHaveBeenLastCalledWith(cards[0], 'read', '')
    await drag('emma', screen.getByText('Give away'))
    expect(onmove).toHaveBeenLastCalledWith(cards[0], 'given', '')
  })
  it('has rows that fold, and says in which a card is dropped', async () => {
    const onmove = vi.fn()
    const onfold = vi.fn()
    const props = { ...board, onmove, onfold, groups: [{ id: 'maja', name: 'Maja' }, { id: 'olle', name: 'Olle' }], group: (c: Card) => c.who }
    const view = render(Board<Card>, props)
    await drag('emma', cell('Wanted 1 Olle'))
    expect(onmove).toHaveBeenLastCalledWith(cards[0], 'wanted', 'olle')
    await userEvent.click(screen.getByRole('button', { name: 'Olle 1' }))
    expect(onfold).toHaveBeenCalledWith(['olle'])
    await view.rerender({ folded: ['olle'] })
    expect(screen.queryByRole('link', { name: 'dracula' })).not.toBeInTheDocument()
    expect(screen.getByRole('button', { name: 'Olle 1' })).toHaveAttribute('aria-expanded', 'false')
  })
})

describe('Panel', () => {
  it('closes with its cross and with Escape, but not from a field', async () => {
    const onclose = vi.fn()
    render(Panel, { title: 'Emma', onclose, children: createRawSnippet(() => ({ render: () => '<input aria-label="Note">' })) })
    expect(screen.getByRole('dialog', { name: 'Emma' })).toHaveFocus()
    await userEvent.type(screen.getByLabelText('Note'), '{Escape}')
    expect(onclose).not.toHaveBeenCalled()
    await userEvent.click(screen.getByRole('button', { name: 'Close' }))
    screen.getByRole('dialog').focus()
    await userEvent.keyboard('{Escape}')
    expect(onclose).toHaveBeenCalledTimes(2)
  })
})

describe('TimelineItem', () => {
  it('says when, in full where the mouse rests', () => {
    render(TimelineItem, { title: 'Maja wrote', time: 'Today', at: '2026-12-26T09:12:00Z' })
    expect(screen.getByText('Today')).toHaveAttribute('datetime', '2026-12-26T09:12:00Z')
    expect(screen.getByText('Today').title).toContain('December')
  })
})
