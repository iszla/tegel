<script lang="ts">
  import Avatar from "../tegel/ui/Avatar.svelte";
  import Fact from "../tegel/ui/Fact.svelte";
  import Facts from "../tegel/ui/Facts.svelte";
  import { Load } from "../tegel/ui/load.svelte";
  import Tag from "../tegel/ui/Tag.svelte";
  import { format, languageName, People, t } from "../workspace";
  import { api, phone, type Customer, type OwnField } from "./api";

  let { customer: c }: { customer: Customer } = $props();

  const people = new People();
  const fields = new Load(api.fields);
  const place = $derived([c.address, [c.postcode, c.city].filter(Boolean).join(" "), c.country === "SE" ? "" : c.country].filter(Boolean).join("\n"));
  const own = ({ kind }: OwnField, value = "") => (!value ? "" : kind === "number" ? format.number(Number(value)) : kind === "date" ? format.date(value) : value);
</script>

{#snippet owner()}<span class="ui-row"><Avatar id={c.owner} name={people.name(c.owner)} />{people.name(c.owner)}</span>{/snippet}
{#snippet website()}<a class="ui-link" href={c.website} target="_blank" rel="noreferrer">{c.website.replace(/^https?:\/\//, "")}</a>{/snippet}
{#snippet tags()}<span class="ui-row">{#each c.tags as tag (tag)}<Tag text={tag} />{/each}</span>{/snippet}

<Facts>
  <Fact label={t("Responsible")} children={c.owner ? owner : undefined} />
  <Fact label={t("Email")} value={c.email} href={`mailto:${c.email}`} />
  <Fact label={t("Phone")} value={c.phone} href={phone(c.phone)} />
  <Fact label={t("Website")} children={c.website ? website : undefined} />
  <Fact label={t("Address")} value={place} />
  <Fact label={t("Company number")} value={c.number} />
  <Fact label={t("VAT number")} value={c.vatNumber} />
  <Fact label={t("Language")} value={c.language && languageName(c.language)} />
  <Fact label={t("Tags")} children={c.tags.length ? tags : undefined} />
  {#each fields.data ?? [] as field (field.id)}<Fact label={field.name} value={own(field, c.values[field.id])} />{/each}
  <Fact label={t("Added")} value={format.date(c.created)} />
</Facts>
