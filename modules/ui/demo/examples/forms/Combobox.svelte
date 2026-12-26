<script lang="ts">
  import Combobox from '../../../browser/ui/Combobox.svelte'
  import Field from '../../../browser/ui/Field.svelte'

  let author = $state('3')
  let genre = $state('')
  let city = $state('')

  async function search(text: string) {
    await new Promise((done) => setTimeout(done, 400))
    if (text === 'x') throw new Error('no')
    return ['Stockholm', 'Göteborg', 'Malmö', 'Uppsala', 'Västerås', 'Örebro'].filter((name) => name.toLowerCase().includes(text.toLowerCase()))
  }
</script>

<div class="ui-stack">
  <Field label="Author" help="One of the suggestions.">
    <Combobox bind:value={author} options={[
      { value: '1', label: 'Ursula K. Le Guin', hint: '23 books' },
      { value: '2', label: 'Terry Pratchett', hint: '41 books' },
      { value: '3', label: 'Tove Jansson', hint: '13 books' },
      { value: '4', label: 'Octavia E. Butler', hint: '15 books' },
    ]} />
  </Field>
  <Field label="Genre" help="Any text will do.">
    <Combobox free bind:value={genre} options={['Fantasy', 'Science fiction', 'Crime', 'Romance']} />
  </Field>
  <Field label="City" help="Asked from a server, which fails on “x”.">
    <Combobox {search} bind:value={city} />
  </Field>
  <p>The values are <code>{author || '–'}</code>, <code>{genre || '–'}</code> and <code>{city || '–'}</code></p>
</div>
