# 0003. Money as int64 cents parsed from the decimal text

- **Status:** Accepted
- **Date:** 2026-12-09

## Context

Every transaction carries an amount. The client sends it as a positive JSON number (`123.45`), and the service records it with the sign of the operation type (`-123.45` for a purchase). Amounts are stored, compared, summed later and returned to the client, so any rounding error is a correctness bug, not a cosmetic one.

Binary floating point cannot represent most decimal fractions exactly (`0.1 + 0.2 != 0.3`), and decoding JSON into `float64` silently loses precision for large values and accepts input the contract rejects (`1e2`, `10.500` collapses to `10.5`). The guidelines rule out floats for money and prefer the standard library over new dependencies.

The input contract is strict: positive, at most two fraction digits (trailing zeros included), no exponent notation, anything else rejected with a clear error.

## Considered options

1. **`float64`**. Native in `encoding/json` and trivial to use. Inexact for decimal fractions, loses digits above 2^53, and cannot tell `10.5` from `10.500` or `1e2` from `100`, so the contract cannot even be validated.
2. **`shopspring/decimal`**. Exact arbitrary-precision decimals, widely used. Adds a dependency, and its flexibility (any scale, exponent input) has to be constrained back to cents anyway; the domain needs no arithmetic beyond a sign flip.
3. **String end-to-end**. No conversion at all, but every rule (positivity, sign, precision) becomes string manipulation, and the database cannot sum or constrain the value as a number.
4. **`math/big.Rat`**. Exact and in the standard library, but heap-allocated, awkward to persist, and far more general than a two-decimal amount needs.
5. **`int64` cents parsed from the decimal text**. The HTTP layer reads the number as `json.Number` (its literal text), and `ledger.ParseAmount` validates the text and converts it to integer cents with `strconv.ParseInt`. Exact, fast, standard library only, maps directly to a PostgreSQL `BIGINT`.

## Decision

Option 5. `ledger.Amount` is an `int64` number of cents. `ParseAmount` accepts only ASCII digits with an optional `.` and one or two fraction digits; it rejects zero, negatives, exponent notation, more than two fraction digits, malformed text and values whose cents overflow `int64`, each with a sentinel error that wraps `ErrInvalidAmount`. `Amount.String()` renders a signed decimal with exactly two fraction digits, so the output format is the same however the client wrote the input (`1.5` comes back as `1.50`).

It is the only option that is exact, validates the contract on the client's own text and adds no dependency.

## Consequences

- No `float32`/`float64` and no float literal may appear in `internal/ledger`; a unit test parses the package sources and fails on either.
- The HTTP layer must decode amounts with `json.Number` (`Decoder.UseNumber` or a `json.Number` field), never through a float.
- The currency is implicitly two-decimal; amounts are bounded by `math.MaxInt64` cents (about 92 quadrillion), which is far beyond any card transaction.
- Arithmetic on amounts (sums, balances) must check for overflow if it is ever added.

## When to revisit

- Multiple currencies with different minor units (JPY has none, some have three): the amount needs a currency and a scale.
- Interest, fees or splits that produce fractions of a cent: move to an exact decimal type with an explicit rounding mode.
