# PER Platform Integration Contract

Estado: diseño de integración incremental. Este documento no declara terminadas las capacidades que enumera.

## Objetivo

Unificar en el plano de control PER la administración de contenido, nodos, ANS, aplicaciones, contratos AOS y ejecución aislada. PER sigue siendo la autoridad de identidad, custodia, autorización, evolución y recuperación. Los demás componentes se conectan mediante adaptadores explícitos; no se crean rutas paralelas de mutación.

## Inventario verificado en el código de PER

| Subsistema | Código existente | Límite actual |
|---|---|---|
| Identidad y evolución | `runtime/transition.go`, `runtime/ipfs_store.go` | Las mutaciones confirmadas deben usar `Entity.RequestTransition`. |
| Contenido | `IPFSStore` + `nodeadmin/blocks.go` | Carga, catálogo, inspección y descarga CID autenticados; descubrimiento DHT y recuperación individual Bitswap con verificación CID. Límite del panel: 4 MiB por bloque. |
| Entidades RootCID | `runtime/entity_sync.go`, `nodeadmin/entities.go` | Publicación de DAG y recuperación completa firmada/validada con instalación atómica. El panel/MCP lo exponen; la recuperación remota requiere allowlist de custodia por RootCID. |
| ANS | `runtime/ans.go`, `ans_global.go`, `ans_kademlia.go`, `ans_http.go`; `nodeadmin/ans.go` | ANS local y global integrado en HTTP/MCP/panel. Global usa Kademlia PER `/prismatec-per` y Pebble `ans-dht`, opt-in mediante `PER_ANS_BOOTSTRAP_PEERS`. No equivale a DNS ni prueba disponibilidad entre VPS reales. |
| AOS | `aos_manifest.go`, `aos_contracts.go`, `aos_assembly.go`, `aos_definition.go` | Validación, resolución, composición y definición versionada existen; assembly no despliega ni ejecuta código. |
| Control plane | `nodeadmin/server.go`, `dashboard.go`, `mcp.go` | Estado, peers, LispAI, AOS declarativo, Data Explorer, proveedores por CID y operaciones de inspección/publicación/recuperación completa de entidades vía HTTP/MCP. El ciclo de vida de aplicaciones sigue pendiente. |
| Almacenamiento remoto | Cloudflare Durable Objects y mirror | Persistencia remota; no es un peer libp2p ni un runtime de aplicaciones. |

## Contratos de integración

### 1. Data Explorer

- Carga de contenido mediante el nodo autenticado; calcula CIDv1/raw/SHA-256 y persiste el bloque.
- Catálogo, inspección y descarga de bloques locales; la interfaz administrativa limita cargas y recuperaciones individuales a 4 MiB.
- En esta rama, `GET /api/v1/blocks/{cid}/providers` consulta Amino DHT, conecta proveedores y negocia Bitswap 1.2.0; separa anuncios, peers alcanzables y peers compatibles.
- `POST /api/v1/blocks/{cid}/retrieve` recupera el bloque por Bitswap, verifica el CID completo y lo fija en el almacén activo.
- `POST /api/v1/blocks/{cid}/retrieve-from-peer` recibe un `peer_id` explícito y usa el protocolo nativo `/prismatec-per/block-exchange/1.0.0`; no depende de anuncios de proveedores Amino DHT. Rechaza bloques privados, verifica el CID y fija el bloque recuperado. MCP: `per.data.retrieve_from_peer`.
- MCP ofrece las mismas operaciones como `per.data.providers` y `per.data.retrieve`.
- La recuperación de bloques individuales no debe confundirse con recuperación completa de una entidad ni con autorización de custodia.
- El control plane también expone `GET /api/v1/entities/{rootCID}`, `POST /api/v1/entities/{rootCID}/provide` y `POST /api/v1/entities/{rootCID}/sync`; MCP: `per.entity.inspect`, `per.entity.provide`, `per.entity.sync`.
- La recuperación completa usa `EntitySync`: descubre el locator estable RootCID, verifica la firma del manifiesto contra el PeerID conectado, aplica una política de custodia RootCID-scoped, recupera commit/record/outbox/cognition/AOS dependencies, valida la cadena causal y realiza instalación atómica. El panel informa atomic install solo tras el retorno exitoso del runtime.
- El nodo de producción configura `PER_PROVIDER_CUSTODY_ALLOWLIST=rootCID=peerID[,peerID];rootCID2=peerID`; sin política, la publicación sigue disponible pero la recuperación remota se rechaza por defecto.
- Catálogo debe distinguir bloque local, pin local, bloque privado y ubicación remota confirmada.
- En almacenes Cloudflare compartidos, API y MCP exponen `storage_scope` (`node_local`, `shared_backend` o `local_and_shared_backend`); un pin compartido no se presenta como custodia exclusiva del nodo.
- Nunca anunciar un proveedor por el mero hecho de conocer un CID.
- Los bloques privados no se sirven por el endpoint público de contenido.
- La primera versión no promete nombres de archivo persistentes ni búsqueda full-text hasta que exista un índice de metadatos durable.

#### Configuración operativa de custodia

El instalador VPS crea PER_PROVIDER_CUSTODY_ALLOWLIST="" en ~/.local/share/prismatec-per/per-node.env. Para autorizar un custodio remoto para un RootCID concreto, edita esa línea con el valor completo entre comillas:

```bash
PER_PROVIDER_CUSTODY_ALLOWLIST="baf...rootCID=12D3Koo...peerID;otroRootCID=12D3Koo...peerID"
```

- El PeerID debe ser el del nodo que publica y conserva la entidad, no el PeerID local.
- Una entrada solo autoriza el RootCID indicado; no concede autoridad sobre otras entidades.
- Mantén el archivo en modo 0600; no publiques sus contenidos ni tokens.
- Tras cambiar la política, reinicia el proceso PER para que lea la nueva configuración. Si la variable queda vacía, sync remoto falla de forma cerrada.
- La publicación de una entidad local no requiere autorizar a un custodio remoto.

### 2. Inventario de nodos y proveedores

- Un peer conectado no es necesariamente custodio de un bloque.
- Una entrada DHT no demuestra disponibilidad.
- El endpoint de proveedores distingue registro DHT, conexión y negociación real del protocolo Bitswap; no afirma que el bloque se haya recuperado.
- Una copia remota solo se confirma tras transferencia completa y verificación CID; el bloque recuperado queda fijado localmente.
- El panel mostrará por separado peers conectados, peers conocidos, proveedores anunciados y proveedores verificados.

### 3. ANS

- Mantener separados los namespaces local y global.
- Cada registro conserva firma Ed25519, RootCID, versión monotónica y ContentCID.
- `ANSRecord.Version` y `ANSRecord.EntityVersion` son contadores independientes; el segundo fija el snapshot PER cuya clave propietaria autorizó el registro. Los registros sin `EntityVersion` no pueden servir aplicaciones.
- Actualizar nombres requiere comprobar titularidad y versión; no se permite sobrescritura silenciosa.
- La resolución de un nombre no otorga permisos ni sustituye la autorización del organismo.
- `RootANSRecordAuthorizer` verifica el historial PER completo, las transiciones de vinculación/transferencia de propietario y la continuidad de las evidencias antes de autorizar serving.
- El nodo de producción crea `ANSRegistry` con ese autorizador: publicación local/global exige autoridad RootCID, las transferencias PER válidas pueden cambiar la clave propietaria y las claves ajenas se rechazan. La resolución global revalida checkpoints cacheados y actualiza los firmados por propietarios anteriores.
- `NewANSHTTPHandlerWithResolver` permite resolver explícitamente ANS local o global. El handler no realiza fallback entre namespaces.
- El binario de producción conecta el handler a un listener separado, activado solo mediante `PER_APP_HTTP_ADDR` y `PER_APP_ANS_SCOPE=local|global`.
- El listener de aplicaciones nunca monta dashboard ni MCP. La administración continúa en `PER_ADMIN_HTTP_ADDR`, loopback por defecto.
- Global serving usa `ANSGlobalDiscovery.Resolve` y requiere `PER_ANS_BOOTSTRAP_PEERS`. Local serving se limita al `PER_PROVIDER_NETWORK_ID` configurado.
- El nodo debe tener la historia RootCID completa y el ContentCID de la app en su almacenamiento local. Las entidades remotas se sincronizan antes mediante `EntitySync` con allowlist de custodia RootCID-scoped; los bundles faltantes deben recuperarse y fijarse en el nodo por separado.
- El serving actual es estático: GET/HEAD de archivos, verificación de autoridad RootCID, lectura CID-verificada, rechazo de traversal y cabeceras básicas de seguridad. No ejecuta WASM ni código del servidor.
- La descarga automática del bundle desde proveedores no forma parte de este incremento. Si falta el bloque, el listener devuelve 503; si no puede verificarse autoridad, devuelve 403.
- La configuración de hosting no abre firewall ni altera el VPS. El operador expone explícitamente el puerto de apps; nunca debe publicar el puerto administrativo 8788.
- El objetivo de publicación de apps será `nombre.app.ans`; su nombre estable no dependerá de una IP de VPS.

La integración global ya está en `main`: expone `POST /api/v1/ans/global/publish`, `GET /api/v1/ans/global/{name}`, MCP `per.ans.global.publish` y `per.ans.global.resolve`, además de controles en el panel. Usa Kademlia PER separado (`/prismatec-per`) y Pebble dedicado (`ans-dht`), habilitado solo cuando `PER_ANS_BOOTSTRAP_PEERS` contiene multiaddrs completos de nodos PER que ejecuten el mismo protocolo. Los bootstrap públicos IPFS no sirven como bootstrap ANS. Sin esa configuración, las operaciones globales responden servicio no disponible. La integración tiene pruebas de validación, persistencia/reinicio y recuperación entre procesos; aún falta una prueba operativa entre dos VPS reales. El registro local conserva `POST /api/v1/ans/register`, `GET /api/v1/ans/{name}` y MCP `per.ans.register`/`per.ans.resolve`, limitado a `PER_PROVIDER_NETWORK_ID`.

#### Autoridad propietaria ANS vinculada a RootCID

- La primera clave propietaria se fija mediante `BindANSOwnerKeyOperation` con capacidad `ans:owner:bind`.
- Un cambio posterior exige `TransferANSOwnerKeyOperation` y firma Ed25519 del propietario anterior sobre `ANSOwnerTransferSigningBytes`, que liga RootCID, versión esperada, ID de transición y nueva clave.
- Las transiciones genéricas no pueden modificar ni borrar la clave reservada. Se rechazan registros firmados por el propietario anterior, registros retroactivos del nuevo propietario y cadenas de evidencia desconectadas.
- Si el historial completo no está disponible o no puede verificarse, la autorización falla cerrada.


### 4. Aplicaciones y contratos AOS

- AOSManifest sigue siendo la descripción canónica y versionada.
- `ResolveAOSContracts` exige bindings explícitos y versiones exactas.
- `AssembleAOSManifest` produce un plan; no se interpreta como despliegue o ejecución.
- Una activación de definición sigue pasando por `RequestTransition`.
- El placement se registra como intención hasta que el nodo destino confirme recepción, validación y disponibilidad.
- Un despliegue solo se marca activo tras comprobar el artefacto por CID en el nodo destino.

### 5. Ejecución aislada

- WASM es la primera unidad de ejecución portable.
- El adaptador de ejecución deberá imponer capacidades concedidas por PER, límites de memoria, tiempo, tamaño de entrada/salida y ausencia de acceso implícito al host.
- Las capacidades declaradas en un manifiesto AOS son descriptivas; no conceden autoridad.
- No se ejecutan comandos shell, binarios nativos ni plugins Go arbitrarios desde el panel.

### 6. MCP

- Las herramientas MCP deben llamar a los mismos servicios del plano HTTP, no implementar una segunda lógica.
- Lecturas pueden ser directas; mutaciones requieren autenticación, capacidad, expected version y evidencia según corresponda.
- Operaciones de publicación/despliegue deben ser idempotentes o incluir un identificador de operación.

## Secuencia de implementación

1. **Data Explorer (base integrada):** carga, catálogo de bloques locales, inspección CID, descarga y privacidad.
2. **Provider inventory / recuperación de bloques (integrado):** consulta DHT, conexión, negociación Bitswap, recuperación CID-verificada y pin local.
3. **Recuperación completa RootCID (integrada en runtime y control plane):** publicación de DAG, manifiesto firmado, política de custodia por RootCID, validación de historial y dependencias, instalación atómica. Falta validar el flujo con dos nodos VPS reales y una política de custodia configurada por el operador.
4. **ANS application hosting (serving estático integrado, recuperación distribuida pendiente):** listener HTTP separado y opt-in, resolución ANS local/global, autorización RootCID por historial PER y lectura CID-verificada de bundles presentes localmente. Falta recuperar automáticamente bundles desde proveedores autorizados, probar entre dos VPS y añadir el ciclo de vida de despliegue.
5. **AOS lifecycle:** crear, validar, resolver contratos, ensamblar, probar y activar definición.
6. **WASM deployment:** empaquetar módulo, verificar CID, desplegar en nodo destino, ejecutar en sandbox y registrar resultado.
7. **PER Studio:** unificar estado de red, datos, ANS, contratos, aplicaciones, logs y pruebas.

## Criterios de aceptación de extremo a extremo

- Subir un archivo en el nodo A produce un CID verificable y visible en el catálogo.
- Descargarlo desde el nodo A reproduce exactamente el hash/CID original.
- El nodo B obtiene el bloque desde A por el mecanismo de intercambio y verifica el mismo CID.
- El panel distingue correctamente dónde existe una copia comprobada y dónde solo hay un anuncio.
- Registrar `demo.app.ans` requiere firma y autoridad; resolverlo devuelve el RootCID y ContentCID esperados.
- El HTTP serving de ANS entrega el contenido correcto y rechaza contenido ausente, privado o no autorizado.
- Un manifiesto AOS con binding incompatible falla antes de activación.
- Un contrato/definición AOS activado se recupera con su versión y bloque inmutable tras reinicio.
- Una app WASM se ejecuta con capacidades explícitas y límites; no puede acceder al host fuera de ellas.
- Las mismas operaciones de lectura y mutación están disponibles por HTTP y MCP con idénticas reglas de autoridad.

## Reglas de entrega

- Trabajar en ramas y PR; no modificar `main` directamente.
- No mezclar cambios de arquitectura con pruebas de interoperabilidad no relacionadas.
- Cada etapa incluye pruebas unitarias, de integración y, cuando aplique, pruebas entre dos procesos/nodos.
- Ejecutar al menos tres ciclos de verificación para cambios de código: suite dirigida, suite completa/race y revisión de regresiones/seguridad.
- No activar servicios facturables ni cambiar configuración de Cloudflare/VPS sin autorización específica.
- Documentar claramente qué está implementado, qué está probado y qué sigue siendo una limitación.
