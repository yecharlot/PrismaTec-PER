// ES: Este archivo contiene los identificadores de continuidad, custodia y transporte.
// Su separación semántica evita tratar la ubicación como identidad.
// EN: This file contains continuity, custody, and transport identifiers. Their semantic
// separation prevents treating location as identity.
package per

// Identity keeps conceptual identity, custody, and transport identity distinct.
//
// ES: RootCID nombra la continuidad conceptual; NodeID identifica quién custodia
// actualmente la entidad; PeerID identifica un extremo de transporte. Ninguno se
// deriva automáticamente de otro, porque hacerlo confundiría continuidad con ubicación.
// EN: RootCID names conceptual continuity; NodeID identifies the current custodian;
// PeerID identifies a transport endpoint. None is automatically derived from another,
// because doing so would conflate continuity with location.
type Identity struct {
	RootCID RootCID `json:"root_cid"`
	NodeID  NodeID  `json:"node_id"`
	PeerID  PeerID  `json:"peer_id"`
}

// RootCID is the stable conceptual identity of a persistent entity.
// ES: Permanece asociada a la entidad aunque cambien procesos, custodios o transportes.
// EN: It remains associated with the entity even when processes, custodians, or transports change.
type RootCID string

// NodeID identifies the node currently entrusted with custody of an entity.
// ES: Es una relación de custodia mutable, no la identidad de la entidad.
// EN: It is a mutable custody relationship, not the identity of the entity.
type NodeID string

// PeerID identifies a transport participant.
// ES: Sirve para comunicación y no constituye autoridad ni identidad conceptual.
// EN: It serves communication and is neither authority nor conceptual identity.
type PeerID string
