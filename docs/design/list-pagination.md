# List Pagination Contract

Paginated application lists use one endpoint and one response envelope. The
query parameters select the server-side window; clients do not fetch every page
to implement a page at a time.

Supported request forms are:

| Form        | Parameters                 | Use                                                          |
| ----------- | -------------------------- | ------------------------------------------------------------ |
| Full list   | none                       | Bounded candidate lists that the UI needs in full            |
| Page number | `page`, `page_size`        | Searchable catalogs and tables with direct page navigation   |
| Cursor      | `limit`, optional `cursor` | Append-only timelines and large histories                    |
| Offset      | `offset`, `limit`          | Audit and other lists that need a numeric continuation point |

Pagination forms cannot be mixed. `page_size` and `limit` are limited to 200.
The `mode` parameter is intentionally absent; the supplied parameter pair
determines the mode.

Every response has the same fields:

```json
{
  "items": [],
  "total": 0,
  "has_more": false,
  "next": null
}
```

`total` is exact for full-list, page-number, and offset queries. Cursor queries
leave it `null` to avoid a count query on every continuation. `next` is the
next page number, offset, or opaque cursor token according to the request form.
It is `null` when no further results exist. Empty results always use an empty
`items` array.

The application UI currently uses this contract for organizations, resources,
skills, experts, expert groups, inspection tasks, runs, events, notification
channels and rules, notification records, and audit logs. Agent discovery tools
have their own tool-call schema and are outside the REST list contract.
