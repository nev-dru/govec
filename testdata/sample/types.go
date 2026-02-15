package sample

// OrderCreatedEvent is published when a new order is placed.
type OrderCreatedEvent struct {
	OrderID    string
	CustomerID string
	Items      []LineItem
	Total      float64
}

// LineItem represents a single item in an order.
type LineItem struct {
	ProductID string
	Quantity  int
	Price     float64
}

// Order represents a persisted order.
type Order struct {
	ID         string
	CustomerID string
	Items      []LineItem
	Status     string
}

// OrderRepository persists orders.
type OrderRepository interface {
	Save(ctx interface{}, order Order) error
	FindByID(ctx interface{}, id string) (Order, error)
}

// BillingClient handles billing operations.
type BillingClient interface {
	CreateInvoice(ctx interface{}, order Order) error
}
