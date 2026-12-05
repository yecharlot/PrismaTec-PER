// ES: La memoria representa el estado actual y sus borradores de transición. Este
// archivo conserva juntas las operaciones de lectura y copia para hacer visible la
// frontera entre memoria confirmada e intentos de evolución.
// EN: Memory represents current state and transition drafts. This file keeps read and
// copy operations together to make the boundary between committed memory and evolution
// attempts explicit.
package per

import "sort"

// Snapshot is an immutable view: Data always returns a defensive copy.
//
// ES: Una instantánea permite leer memoria y versión sin entregar acceso de escritura.
// EN: A snapshot permits reading memory and version without granting write access.
type Snapshot struct {
	Version uint64 `json:"version"`
	ContentManifestCID ContentManifestCID `json:"content_manifest_cid,omitempty"`
	values map[string]string
}

// Data returns a copy of the snapshot's key/value memory.
// ES: Modificar el mapa retornado no modifica la entidad ni la instantánea.
// EN: Mutating the returned map changes neither the entity nor this snapshot.
func (s Snapshot) Data() map[string]string { return clone(s.values) }

// Value retrieves one value from the snapshot without exposing its backing map.
// ES: La lectura aislada evita que el consumidor pueda alterar memoria interna.
// EN: This isolated read prevents consumers from altering internal memory.
func (s Snapshot) Value(key string) (string, bool) { value, ok := s.values[key]; return value, ok }

// SortedKeys returns keys in stable order for reproducible inspection.
// ES: No concede acceso de escritura y ordena claves para reportes reproducibles.
// EN: It grants no write access and sorts keys for reproducible reports.
func (s Snapshot) SortedKeys() []string {
	keys := make([]string, 0, len(s.values))
	for key := range s.values {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// MutableState is a transition-local draft, never the entity's committed memory.
//
// ES: Solo existe durante una propuesta. Sus cambios se descartan ante cualquier error
// y se hacen visibles únicamente después de persistencia y replicación exitosas.
// EN: It exists only during a proposal. Its changes are discarded on any error and
// become visible only after successful persistence and replication.
type MutableState struct{ values map[string]string }

// Set writes into the isolated draft, not into committed entity memory.
// ES: No ofrece una ruta para escribir directamente en la entidad.
// EN: It provides no route for writing directly to the entity.
func (s *MutableState) Set(key, value string) { s.values[key] = value }

// Delete removes a key from the isolated draft.
// ES: La eliminación queda sujeta a las mismas verificaciones que cualquier cambio.
// EN: Deletion is subject to the same checks as every other change.
func (s *MutableState) Delete(key string) { delete(s.values, key) }

// Value reads from a transition-local draft.
// ES: Permite que la operación calcule cambios sin inspeccionar el estado confirmado.
// EN: It lets an operation calculate changes without inspecting committed state.
func (s *MutableState) Value(key string) (string, bool) { value, ok := s.values[key]; return value, ok }

// clone makes an independent copy of the runtime's string map.
// ES: Centralizar esta copia ayuda a revisar todas las fronteras de memoria del paquete.
// EN: Centralizing this copy makes the package's memory boundaries easy to audit.
func clone(values map[string]string) map[string]string {
	copied := make(map[string]string, len(values))
	for key, value := range values {
		copied[key] = value
	}
	return copied
}
