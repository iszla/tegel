// From tegel modules/ui (local). Don't edit: `tegel sync` updates it. sha256:d1f81c587fb439eeaf32808feb205ef9b041b48ad06dcb9e16f0c33baacba7f4
import { getContext, setContext } from 'svelte'

const KEY = Symbol('tegel-field')

/** What a control needs to belong to the `<Field>` around it. */
export interface FieldAttributes {
  id: string
  'aria-describedby'?: string
  'aria-invalid'?: true
}

export const provideField = (attributes: () => FieldAttributes) => setContext(KEY, attributes)

/** The attributes from the `<Field>` around a control, for controls of a service's own too. Call it while the component starts. */
export function useField(): () => FieldAttributes | undefined {
  return getContext<(() => FieldAttributes) | undefined>(KEY) ?? (() => undefined)
}
