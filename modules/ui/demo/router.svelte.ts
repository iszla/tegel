/** The address, without loading the page again where the browser has the Navigation API. */
class Address { path = $state(location.pathname) }
export const address = new Address()

type Navigate = Event & { canIntercept: boolean; hashChange: boolean; downloadRequest: string | null; destination: { url: string }; intercept: (o: { handler: () => Promise<void> }) => void }
;(window as { navigation?: EventTarget }).navigation?.addEventListener('navigate', (e) => {
  const event = e as Navigate
  if (!event.canIntercept || event.hashChange || event.downloadRequest !== null) return
  event.intercept({ handler: async () => { address.path = new URL(event.destination.url).pathname } })
})
