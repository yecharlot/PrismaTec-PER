# Modelo de Autoridad / Authority Model

## ES

La autoridad es la legitimidad para provocar evolución, no una propiedad inferida por conocer un identificador o alcanzar un endpoint. Autenticación verifica quién es el actor; autoridad determina si puede actuar sobre esta entidad; capacidad limita qué clase de transición puede solicitar.

El modelo de referencia conserva propietario y concesiones explícitas por actor. En producción, concesiones, revocación, delegación, expiración y políticas criptográficas requieren un adaptador de gobernanza definido por el despliegue. El runtime falla cerrado si no hay autenticador, persistidor o replicador configurado.

La autoridad permanece bajo decisión de la entidad y debe evolucionar también mediante transiciones autorizadas. Ningún servicio puede escribir al margen de `RequestTransition()`.

## EN

Authority is legitimacy to cause evolution, not a property inferred from knowing an identifier or reaching an endpoint. Authentication verifies who the actor is; authority determines whether they may act on this entity; capability limits what class of transition they may request.

The reference model keeps owner and explicit per-actor grants. In production, grants, revocation, delegation, expiration, and cryptographic policy require a deployment-defined governance adapter. The runtime fails closed when no authenticator, persister, or replicator is configured.

Authority remains under the entity's decision and must itself evolve through authorized transitions. No service may write around `RequestTransition()`.
