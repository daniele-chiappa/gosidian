/**
 * The addresses made from a vault path, each segment escaped and the
 * slashes kept. A module that imports nothing: a chunk loaded on demand
 * takes it without what planciaKey brings.
 */
export const encodePath = (path: string): string => path.split('/').map(encodeURIComponent).join('/')

/** A note's deep link, `/notes/<path>`. */
export const noteHref = (path: string): string => '/notes/' + encodePath(path)

/** Where a vault file is served, which the session's cookie opens (ADR-022). */
export const vaultFileHref = (path: string): string => '/vault-files/' + encodePath(path)
