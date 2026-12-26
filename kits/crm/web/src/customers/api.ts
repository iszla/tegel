import * as sdk from "../client";
import type { CustomersChangeDto, CustomersContactDto, CustomersFieldDto, CustomersImportDto, CustomersNewDto } from "../client";
import { tenantPrefix, unwrap } from "../workspace";

export type { CustomersColumnsDto as Columns, CustomersContactDto as Contact, CustomersCustomerDto as Customer, CustomersFieldDto as OwnField, CustomersImportedDto as Imported, CustomersLikeDto as Like } from "../client";

export type Filter = { q?: string; kind?: "company" | "person"; tag?: string; owner?: string; archived?: boolean; sort?: "name" | "updated" | "created" };

export const PAGE = 50;

export const api = {
  list: (f: Filter, offset: number, limit = PAGE) => unwrap(sdk.customersList({ query: { ...f, offset, limit } })),
  get: (id: string) => unwrap(sdk.customersGet({ path: { id } })),
  create: (body: CustomersNewDto) => unwrap(sdk.customersCreate({ body })),
  update: (id: string, body: CustomersChangeDto) => unwrap(sdk.customersUpdate({ path: { id }, body })),
  archive: (id: string, archived: boolean) => unwrap(sdk.customersArchive({ path: { id }, body: { archived } })),
  erase: (id: string) => unwrap(sdk.customersErase({ path: { id } })),
  about: (id: string, contact = "") => unwrap(sdk.customersAbout({ path: { id }, query: { contact } })),
  like: (query: { name?: string; number?: string; email?: string }) => unwrap(sdk.customersLike({ query })),
  tags: () => unwrap(sdk.customersTags()),
  saveContact: async (id: string, body: CustomersContactDto) => {
    if (body.id) await unwrap(sdk.customersUpdateContact({ path: { id, contact: body.id }, body }));
    else await unwrap(sdk.customersAddContact({ path: { id }, body }));
  },
  eraseContact: (id: string, contact: string) => unwrap(sdk.customersEraseContact({ path: { id, contact } })),
  fields: () => unwrap(sdk.customersFields()),
  setFields: (body: CustomersFieldDto[]) => unwrap(sdk.customersSetFields({ body })),
  columns: (file: string) => unwrap(sdk.customersReadColumns({ body: { file } })),
  import: (body: CustomersImportDto) => unwrap(sdk.customersImport({ body })),
};

// exportUrl downloads the customers of a filter as CSV.
export function exportUrl(f: Filter): string {
  const q = new URLSearchParams();
  for (const [k, v] of Object.entries(f)) if (v) q.set(k, String(v));
  return `${tenantPrefix()}/api/customers/export?${q}`;
}

/** Saves everything held about a customer or a contact as a file, for the person it is about. */
export async function download(id: string, contact = "") {
  const about = await api.about(id, contact);
  const url = URL.createObjectURL(new Blob([JSON.stringify(about, null, 2)], { type: "application/json" }));
  Object.assign(document.createElement("a"), { href: url, download: `${contact || id}.json` }).click();
  URL.revokeObjectURL(url);
}

/** The address that calls a number. */
export const phone = (number: string) => `tel:${number.replace(/[^+\d]/g, "")}`;
