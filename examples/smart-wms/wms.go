// Package smartwms demonstrates warehouse-domain transitions using the PER runtime.
//
// ES: Este experimento mínimo muestra que los servicios pueden proponer operaciones,
// mientras que invariantes y commit permanecen dentro de las entidades persistentes.
// No es un WMS completo ni introduce escrituras directas o autoridad de servicio.
// EN: This minimal experiment shows services proposing operations while invariants and
// commit remain inside persistent entities. It is not a complete WMS and introduces no
// direct writes or service-owned authority.
package smartwms

import (
	"errors"
	"fmt"

	per "github.com/yecharlot/PrismaTec-PER/runtime"
)

// EntitySet names the five persistent-entity roles in the Smart-WMS experiment.
// ES: Cada rol usa el mismo Transition Engine y conserva su propio RootCID e invariantes.
// EN: Every role uses the same Transition Engine and keeps its own RootCID and invariants.
type EntitySet struct {
	Warehouse *per.Entity
	Inventory *per.Entity
	PurchaseOrder *per.Entity
	SalesOrder *per.Entity
	Transfer *per.Entity
}

// RequireNonNegativeQuantity is an inventory invariant evaluated before every commit.
// ES: Rechaza cantidades negativas, protegiendo una regla de dominio en la entidad.
// EN: It rejects negative quantities, protecting a domain rule inside the entity.
func RequireNonNegativeQuantity(snapshot per.Snapshot) error {
	value, ok := snapshot.Value("quantity")
	if !ok { return nil }
	var quantity int
	if _, err := fmt.Sscanf(value, "%d", &quantity); err != nil { return fmt.Errorf("quantity must be an integer: %w", err) }
	if quantity < 0 { return errors.New("quantity cannot be negative") }
	return nil
}

// SetValue is an example domain operation that can change only a transition draft.
// ES: La operación no recibe el Entity; toda propuesta sigue sujeta a autoridad e invariantes.
// EN: The operation receives no Entity; every proposal remains subject to authority and invariants.
type SetValue struct { Key string; Value string }

// Apply stages a key/value change in the isolated runtime draft.
// ES: El cambio no se hace visible hasta que RequestTransition complete el commit.
// EN: The change is not visible until RequestTransition completes the commit.
func (operation SetValue) Apply(state *per.MutableState) error {
	if operation.Key == "" { return errors.New("key must not be empty") }
	state.Set(operation.Key, operation.Value)
	return nil
}
