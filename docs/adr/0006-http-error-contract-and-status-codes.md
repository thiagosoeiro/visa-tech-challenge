# 0006. HTTP error contract and status codes

- **Status:** Accepted
- **Date:** 2026-12-09

## Context

The API has three endpoints and a dozen ways a request can fail: a body that is not JSON, a field of the wrong type, an amount that breaks the money rules, a document number already in use, an unknown account, a reused idempotency key, a database outage. Clients need one error shape they can parse and status codes that tell them whether to fix the request, look elsewhere or retry. The challenge statement fixes neither.

Some failures look alike but mean different things to a client. An unknown account is the missing resource itself on `GET /accounts/:accountId`, but on `POST /transactions` it is one field of a body that is otherwise well formed. JSON that cannot be parsed is a different mistake from parsed JSON whose values break a rule.

## Considered options

1. **Ad hoc `{"error": "..."}` bodies.** The smallest possible shape, but every client has to learn this API's own format, and nothing marks a body as an error apart from the status.
2. **RFC 9457 problem details with registered problem types.** A `type` URI for each failure (`/problems/invalid-amount`, ...) with its own title. Gives clients a machine-readable code, but every type needs a stable URI and documentation, which is a lot for this many failures.
3. **RFC 9457 problem details with `type: about:blank`.** The standard `application/problem+json` shape (`type`, `title`, `status`, `detail`). The title is the HTTP status text and `detail` says exactly what failed. A plain struct, no library.

## Decision

Option 3. It is the standard shape, which generic clients and tooling already understand. A client tells failures apart by status code, and a person reads `detail`. One table in `internal/httpapi/problem.go` maps each expected error to its status with `errors.Is`, so each mapping lives in one place.

| Status | When |
|--------|------|
| `400 Bad Request` | The body is not exactly one JSON object (syntax error, empty, trailing data), has a field the endpoint does not declare, or the path id is not a positive integer |
| `404 Not Found` | `GET /accounts/:accountId` for an account that does not exist; any unknown route |
| `409 Conflict` | The document number already belongs to an account |
| `413 Content Too Large` | The body exceeds 1 MiB |
| `422 Unprocessable Content` | Well-formed JSON whose values break a rule: a field of the wrong JSON type (including an amount sent as a string), an invalid document number or amount, an unknown operation type, an `account_id` that names no account, an invalid idempotency key, or a key reused for a different request |
| `500 Internal Server Error` | Anything else. The error is logged; the client gets a generic detail |

- **400 or 422.** 400 means the server could not read the request as this endpoint's JSON at all, so the client has a bug in how it builds requests. 422 means the request was read but its content is refused, which usually comes from the end user's data. A field of the wrong JSON type is parsed fine but carries the wrong value, so it is 422, the same as an amount sent as a JSON string. Unknown fields are 400, because they almost always point to a typo in the client.
- **404 or 422 for a missing account.** On `GET` the account is the resource the URL names, so 404. On `POST /transactions` the URL (`/transactions`) exists and the account is a value in the body. A 404 there would suggest the endpoint is missing, so it is 422 with the detail "account not found".
- **No internal details on 500.** An unexpected error's message can name tables, hosts or credentials. It goes to the log, and the client gets "an unexpected error occurred". A recovered panic gets the same answer.

## Consequences

- Every error response, including unknown routes and recovered panics, is `application/problem+json`. Handlers never write error bodies themselves: they call the shared writer, and adding a domain error means adding one row to the table.
- With `about:blank`, two failures that share a status (a validation error and a reused idempotency key, both 422) can only be told apart by `detail`, which is meant for people, not code.
- The `detail` of an expected error is the error's message, so domain error messages are part of the public contract and must not carry internal data.

## When to revisit

When a client needs to branch on the cause of a failure that shares a status code with another one: then introduce registered problem types (option 2) for those cases, keeping `about:blank` for the rest.
