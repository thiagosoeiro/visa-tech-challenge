package ledger

import (
	"errors"
	"fmt"
	"maps"
	"slices"
)

// OperationType is the kind of a transaction. It decides the sign of the
// recorded amount: debit operations are negative, the credit voucher is
// positive.
type OperationType int64

// The operation types a cardholder can perform, by their public id.
const (
	NormalPurchase           OperationType = 1
	PurchaseWithInstallments OperationType = 2
	Withdrawal               OperationType = 3
	CreditVoucher            OperationType = 4
)

// ErrUnknownOperationType reports an id that names no operation type.
var ErrUnknownOperationType = errors.New("unknown operation type")

type operationTypeRule struct {
	description string
	credit      bool // credit operations keep the amount positive; the rest are debits
}

// operationTypeRules is the single home of every operation type's
// description and sign: adding a type is one constant and one entry here.
var operationTypeRules = map[OperationType]operationTypeRule{
	NormalPurchase:           {description: "Normal Purchase"},
	PurchaseWithInstallments: {description: "Purchase with installments"},
	Withdrawal:               {description: "Withdrawal"},
	CreditVoucher:            {description: "Credit Voucher", credit: true},
}

// ParseOperationType returns the operation type with the given id.
func ParseOperationType(id int64) (OperationType, error) {
	opType := OperationType(id)
	if _, ok := operationTypeRules[opType]; !ok {
		return 0, fmt.Errorf("%w: %d", ErrUnknownOperationType, id)
	}
	return opType, nil
}

// OperationTypes lists every operation type in id order.
func OperationTypes() []OperationType {
	return slices.Sorted(maps.Keys(operationTypeRules))
}

// Description is the human-readable name of the operation type, or "" for an
// unknown one.
func (t OperationType) Description() string {
	return operationTypeRules[t].description
}

// SignedAmount turns the positive amount a client states into the amount
// recorded for this operation type: negative for a debit operation, positive
// for a credit voucher. Negating a positive int64 never overflows.
func (t OperationType) SignedAmount(amount Amount) Amount {
	if operationTypeRules[t].credit {
		return amount
	}
	return -amount
}
