# Modelo de Capacidades / Capability Model

## ES

PER mantiene separadas dos fronteras que no deben confundirse:

1. **Capacidad de transición:** define qué modificación puede proponer un actor sobre una entidad. `RequestTransition()` autentica al actor y verifica que la autoridad de la entidad incluya la capacidad solicitada. No es un permiso de interfaz ni una credencial de transporte.
2. **Capacidad de acceso a contenido privado:** autoriza a un PeerID concreto a leer un CID cifrado exacto dentro de un RootCID y namespace determinados. No concede autoridad para modificar la entidad ni sustituye la política de custodia.

Una `ContentCapability` contiene RootCID, namespace, CID exacto, PeerID destinatario, PeerID emisor, operaciones, serial, ventana temporal y firma Ed25519 del emisor. El custodio verifica la firma contra una clave de emisor explícitamente confiable, la identidad autenticada del solicitante, el alcance exacto, la operación, la vigencia y la revocación. La ausencia de confianza o de autorización falla de forma cerrada.

Las revocaciones se guardan durablemente en cada `IPFSStore`, pero no se propagan automáticamente a todos los custodios. La aplicación u operador debe distribuir los marcadores de revocación a cada nodo que sirve el contenido. La revocación impide futuras entregas cuando llega al custodio; no puede recuperar plaintext ni claves que un destinatario ya haya copiado.

Las claves de contenido no se incluyen en los bloques, manifiestos ni capabilities. Para entregarlas, PER ofrece envelopes que vinculan una clave X25519 del destinatario a su identidad libp2p Ed25519, derivan una clave de envoltura mediante HKDF-SHA-256 y cifran con AES-256-GCM; el emisor firma el envelope. La aplicación debe transportar el envelope por un canal autenticado y proteger las claves privadas. El runtime no publica automáticamente identidades de acuerdo de claves ni distribuye envelopes.

Las capacidades internas de Mind, Gene, Pulse y Memory describen funciones —decisión, ejecución, interacción y continuidad—; sus nombres no conceden privilegios automáticamente. Delegación, gobernanza global y propagación distribuida de revocaciones requieren protocolos y políticas explícitos.

## EN

PER keeps two security boundaries separate:

1. **Transition capability:** defines which state change an actor may propose for an entity. `RequestTransition()` authenticates the actor and verifies that the entity's authority includes the requested capability. It is neither a UI permission nor a transport credential.
2. **Private-content access capability:** authorizes one specific PeerID to read one exact encrypted CID within a given RootCID and namespace. It grants no authority to modify the entity and does not replace custody policy.

A `ContentCapability` contains the RootCID, namespace, exact CID, recipient PeerID, issuer PeerID, operations, serial, validity interval, and the issuer's Ed25519 signature. The custodian verifies the signature against an explicitly trusted issuer key, the requester's authenticated identity, exact scope, operation, validity, and revocation. Missing trust or authorization fails closed.

Revocations are durably stored in each `IPFSStore`, but are not automatically propagated to every custodian. The application or operator must distribute revocation markers to every node serving the content. Revocation prevents future delivery after it reaches a custodian; it cannot retrieve plaintext or keys already copied by a recipient.

Content keys are not included in blocks, manifests, or capabilities. For key delivery, PER provides envelopes that bind a recipient X25519 key to its Ed25519 libp2p identity, derive a wrapping key with HKDF-SHA-256, encrypt with AES-256-GCM, and carry the sender's signature. The application must transport the envelope over an authenticated channel and protect private keys. The runtime does not automatically publish key-agreement identities or distribute envelopes.

Mind, Gene, Pulse, and Memory capabilities describe internal functions—decision, execution, interaction, and continuity; their names grant no privileges automatically. Delegation, global governance, and distributed revocation propagation require explicit protocols and policies.
