# Cardholder Transactions

Records the financial operations a cardholder performs, each one tied to the cardholder's account.

## Language

**Account**:
The record that identifies a cardholder in this service, identified by its document number.
_Avoid_: Customer, client, user, cardholder (as an entity)

**Balance**:
The money an account holds: the sum of every amount recorded against it. It is never negative, so a debit operation larger than the balance is refused.
_Avoid_: Funds, available amount, total

**Cardholder**:
The person or company who owns an account and performs operations.
_Avoid_: Customer, user

**Document number**:
The cardholder's national tax identifier (11 digits for an individual, 14 for a company); it identifies one account.
_Avoid_: CPF, CNPJ, document, tax id

**Transaction**:
One operation performed by a cardholder, permanently recorded against an account with its operation type, amount and event date.
_Avoid_: Movement, entry, operation (for the record itself)

**Operation type**:
The kind of a transaction: normal purchase, purchase with installments, withdrawal or credit voucher. It decides the sign of the amount.
_Avoid_: Transaction type, operation kind

**Debit operation**:
An operation type that takes money from the cardholder (normal purchase, purchase with installments, withdrawal); its amount is recorded as negative.
_Avoid_: Charge, outflow

**Credit voucher**:
The operation type that gives money back to the cardholder; its amount is recorded as positive.
_Avoid_: Refund, credit, payment

**Amount**:
The money value of a transaction, kept in cents. The client always states it as a positive value; the recorded amount carries the sign of the operation type.
_Avoid_: Value, price, balance

**Event date**:
The moment a transaction occurred, as recorded by the service.
_Avoid_: Created at, timestamp, date

**Idempotency key**:
A client-chosen token that marks repeated submissions of the same transaction request, so the transaction is recorded once.
_Avoid_: Request id, dedup key, nonce

**Replay**:
A repeated transaction request with an already-used idempotency key and the same content; it returns the originally recorded transaction.
_Avoid_: Retry, duplicate
