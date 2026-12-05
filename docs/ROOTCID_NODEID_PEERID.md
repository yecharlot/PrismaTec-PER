# RootCID, NodeID y PeerID / RootCID, NodeID, and PeerID

## ES

- **RootCID**: identidad conceptual persistente de la entidad. Sigue a la entidad a través de procesos, aplicaciones y custodios.
- **NodeID**: identidad del nodo que tiene la custodia actual. Puede cambiar sin renombrar la entidad.
- **PeerID**: identidad de un participante o extremo de transporte. Pertenece a comunicación y conectividad.

Nunca deben mezclarse, derivarse uno del otro ni usarse como sustitutos. La autenticación de un PeerID no prueba autoridad sobre un RootCID; la custodia en un NodeID tampoco cambia identidad conceptual.

## EN

- **RootCID**: the entity's persistent conceptual identity. It follows the entity across processes, applications, and custodians.
- **NodeID**: identity of the node holding current custody. It can change without renaming the entity.
- **PeerID**: identity of a transport participant or endpoint. It belongs to communication and connectivity.

They must never be conflated, derived from one another, or used as substitutes. Authentication of a PeerID does not prove authority over a RootCID; custody at a NodeID does not change conceptual identity.
