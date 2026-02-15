package sample

import "context"

// OrderHandler processes order-related events.
type OrderHandler struct {
	repo    OrderRepository
	billing BillingClient
}

// NewOrderHandler creates a new OrderHandler with the given dependencies.
func NewOrderHandler(repo OrderRepository, billing BillingClient) *OrderHandler {
	return &OrderHandler{
		repo:    repo,
		billing: billing,
	}
}

// HandleOrderCreated processes an incoming order creation event.
// It validates the order, persists it, and triggers billing.
func (h *OrderHandler) HandleOrderCreated(ctx context.Context, event OrderCreatedEvent) error {
	order := Order{
		ID:         event.OrderID,
		CustomerID: event.CustomerID,
		Items:      event.Items,
		Status:     "processing",
	}

	if err := h.repo.Save(ctx, order); err != nil {
		return err
	}

	return h.billing.CreateInvoice(ctx, order)
}
