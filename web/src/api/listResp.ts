/** The answer of the routes that list: a page of items, how many there are. */
export interface ListResp<T> {
  items: T[]
  total: number
}
