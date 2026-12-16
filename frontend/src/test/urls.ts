/** The absolute URL of an API path, as the app's client requests it. */
export const apiURL = (path: string) => new URL(`/api/v1${path}`, window.location.origin).href
