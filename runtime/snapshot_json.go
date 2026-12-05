// Snapshot JSON is an adapter boundary: memory must travel with its version rather
// than disappear because the internal map is intentionally private.
// ES: La memoria viaja con la versión para que persistencia/replicación puedan registrar
// el estado completo sin exponer escrituras directas a los consumidores del runtime.
// EN: Memory travels with its version so persistence/replication can record the complete
// state without exposing direct writes to runtime consumers.
package per

import "encoding/json"

type snapshotJSON struct {
	Version uint64 `json:"version"`
	ContentManifestCID ContentManifestCID `json:"content_manifest_cid,omitempty"`
	Values map[string]string `json:"values"`
}

// MarshalJSON serializes the snapshot's values while keeping its in-process map private.
// ES: El JSON conserva el contrato de lectura version + values.
// EN: JSON preserves the read contract of version + values.
func (snapshot Snapshot) MarshalJSON() ([]byte, error) {
	return json.Marshal(snapshotJSON{Version: snapshot.Version, ContentManifestCID: snapshot.ContentManifestCID, Values: snapshot.Data()})
}

// UnmarshalJSON reconstructs a snapshot with an independent memory map.
// ES: El decodificador copia los valores para evitar aliasing con el objeto JSON temporal.
// EN: Decoding copies values to avoid aliasing with the temporary JSON object.
func (snapshot *Snapshot) UnmarshalJSON(data []byte) error {
	var decoded snapshotJSON
	if err := json.Unmarshal(data, &decoded); err != nil {
		return err
	}
	snapshot.Version = decoded.Version
	snapshot.ContentManifestCID = decoded.ContentManifestCID
	snapshot.values = clone(decoded.Values)
	return nil
}
