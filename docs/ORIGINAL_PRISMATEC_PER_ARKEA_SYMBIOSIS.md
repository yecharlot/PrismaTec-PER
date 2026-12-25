# Simbiosis de PrismaTEC original con PER y ARKEA

Estado: integración funcional progresiva en `main`; los contratos de modelos y ejecución computacional ya existen. El aprendizaje y la ejecución neuronal distribuida siguen pendientes de validación.

## Objetivo

Recuperar el valor de los diseños originales de PrismaTEC y convertirlo en capacidades compatibles con el runtime persistente PER y el razonamiento recursivo ARKEA. La integración es aditiva: no se restaura el antiguo servidor monolítico ni se reemplaza ningún límite de autoridad, persistencia o recuperación que ya esté implementado.

## Fuentes contrastadas

- Código original: `research/original-prismatec/main.go` y `research/original-prismatec/index.html`.
- Manual original de IA distribuida: `research/original-prismatec/Manual Creacion IA.docx`.
- Arquitectura actual: `docs/ARCHITECTURE.md` y `README.md`.
- Cognición persistente: `docs/MIND_MODEL.md`.
- Lenguaje y puente simbólico: `docs/LISPAI_RUNTIME_PARITY.md`, `docs/LISPAI_AOS_MANIFEST.md`, `runtime/lispai_gene.go`.
- Diseño ARKEA graph-backed: evolución posterior de la línea ARKEA integrada en `main`; consultar el estado de implementación al final de este documento y el historial de commits para la revisión exacta.

## Lo que ya existe y debe conservarse

1. **Identidad y continuidad:** RootCID identifica la entidad; NodeID identifica custodia; PeerID identifica transporte. Version, ContentCID y CommitCID son conceptos distintos.
2. **Mutación controlada:** `Entity.RequestTransition()` sigue siendo el único camino de commit. Autenticación, autoridad, capability, versión esperada, draft aislado, invariantes, evidencia y persistencia atómica no se pueden eludir.
3. **Memoria recuperable:** los bloques CID, manifiestos, historia, outbox y evidencia se recuperan y verifican; no se sustituye esto por mapas en memoria ni por una segunda memoria paralela.
4. **LispAI:** evaluación simbólica sobre snapshot inmutable; los efectos son propuestas tipadas. El puente LispAI → Mind/Zyrion → Gene → RequestTransition conserva autorización y atomicidad.
5. **Cognición:** Mind coordina creencias tipadas, lógica ternaria, evaluación acotada y propuestas; sus resultados cognitivos pueden quedar vinculados al commit. Mind no concede permisos.
6. **AOS:** declaraciones, contratos, reglas, superficies UI y despliegue se compilan como manifiesto versionado; compilar o ensamblar no ejecuta ni autoriza.
7. **Red:** libp2p, transferencia de bloques, sincronización autorizada, GossipSub y Pulse tienen responsabilidades separadas. Un evento o anuncio no demuestra disponibilidad ni concede autoridad.

## Aportes recuperables del PrismaTEC original

### A. Panel como entorno operativo, no solo monitor

El HTML original presenta una visión integrada: red P2P, IA, LispAI, memoria/IPFS, entidades y relaciones, aplicaciones, nombres y seguridad/auditoría. Esa visión se conserva como producto, pero el panel moderno debe ser un cliente de APIs explícitas del nodo y de sus servicios de dominio.

Superficies funcionales a integrar progresivamente:
- Red y nodos: peers, custodios, conectividad, estado de sincronización y localización de contenido.
- Datos y memoria: publicar, listar, recuperar, verificar CID y mostrar proveedores/custodios conocidos, diferenciando anuncio, disponibilidad y recuperación efectiva.
- Entidades: explorar RootCID, versiones, historia, relaciones, evidencia y custodia.
- LispAI/ARKEA: editor, evaluación explicable, propuestas, trazas, resultados y errores.
- Aplicaciones/AOS: definir, validar, ensamblar, probar y desplegar mediante adaptadores explícitos.
- ANS: resolver nombres y mostrar propietario, versión y destino verificables.
- Seguridad: actores, capabilities, auditoría y resultado de transiciones.
- Actividad/Pulse: eventos derivados de commits, claramente etiquetados como señales y no como fuente de verdad.

No se debe recrear un endpoint antiguo que escriba directamente en memoria, ni conectar la UI a estructuras internas del runtime.

### B. IA distribuida y modelos neuronales

El manual original propone neuronas de entrada/ocultas/salida, conexiones con pesos, inferencia, aprendizaje Hebbiano/supervisado, modelos compartidos y guardar/restaurar modelos mediante CID. Esto aporta una familia de organismos computacionales que PER puede identificar, versionar, custodiar y recuperar.

La adaptación compatible será:
- Un modelo, su topología, parámetros, datos de entrenamiento autorizados y resultados serán artefactos versionados asociados a una entidad/RootCID.
- Los pesos y cambios de topología serán estado propuesto, no escrituras directas.
- Entrenamiento y actualización producirán propuestas con origen, versión, datos/evidencias, algoritmo y métricas reproducibles.
- La aceptación de una actualización pasará por las capabilities, invariantes y transición PER correspondientes.
- Los artefactos se direccionarán por CID y se recuperarán por los mecanismos PER; GossipSub podrá anunciar novedades, pero no sustituirá la recuperación/verificación.
- La inferencia distribuida deberá separar solicitud, selección de ejecutor, autorización de datos, respuesta, evidencia y verificación. Una publicación GossipSub no demuestra que todos los nodos hayan ejecutado la inferencia.

El manual es una especificación conceptual y un conjunto de ejemplos, no evidencia suficiente de entrenamiento distribuido validado. Algunos ejemplos reducen entradas a un promedio y aplican sigmoid; eso no demuestra capacidad para aprender relaciones no lineales como XOR. El ejemplo de spam es heurístico. Estos algoritmos no se copiarán como inteligencia validada.

### C. LispAI y el grafo semántico

Las primitivas originales de entidades, relaciones, neuronas, memoria, nombres, peers e inferencia indican que LispAI debía ser una superficie de composición y operación de la red, no solo un intérprete aislado.

La integración no añadirá primitivas con acceso irrestricto a red, almacenamiento o sistema operativo. Cada primitiva se clasificará como:
- consulta pura sobre snapshot;
- construcción de una propuesta;
- operación Gene registrada, tipada y limitada por capability;
- adaptador externo aislado que devuelve evidencia.

ARKEA puede interpretar, relacionar, descomponer y proponer. La ejecución con efectos continúa bajo PER. Las relaciones semánticas y los hallazgos de ARKEA deberán conservar referencias a versiones y CIDs de origen; similitud léxica sirve para recuperar candidatos, nunca como prueba.

### D. Pulso y comunicación del panel

La intención original de actualizaciones dirigidas y actividad en tiempo real se conserva mediante Pulse y los eventos de entidad ya existentes. La interfaz debe consumir eventos después de commits/replicación confirmados, reconciliarse con la historia persistente y tolerar pérdida o duplicación de señales.

## Mapa de responsabilidades de la simbiosis

| Necesidad original | Responsable actual/propuesto | Regla de integración |
|---|---|---|
| Identidad persistente de organismo | PER Entity / RootCID | No crear una identidad paralela |
| Memoria/IPFS y recuperación | PER IPFSStore, EntitySync y custodios | CID + verificación + autorización |
| LispAI y composición | LispAI + AOS + Gene | Efectos solo por RequestTransition |
| Reglas, creencias y lógica ternaria | PrismaTec-Core + Mind/Zyrion | Indeterminado permanece explícito |
| Abstracción recursiva, grafo intelectual y planificación | ARKEA | Propuestas con evidencia; sin autoridad propia |
| Neuronas, sinapsis y modelos | Dominio de modelos computacionales sobre PER, con planificación/validación ARKEA | Topología y pesos versionados; entrenamiento auditable |
| Descubrimiento y ejecución distribuida | libp2p / servicios de ejecución PER | Separar anuncio, disponibilidad, autorización y resultado |
| Panel visual | Adaptador UI sobre APIs/MCP tipados | Nunca acceso directo al estado confirmado |
| Nombres y publicación de apps | ANS + AOS + adaptadores de serving | Propiedad y despliegue explícitos |

## Límites conocidos y decisiones pendientes

- ARKEA dispone de una ruta acotada de abstracción recursiva, composición tipada, evaluación con evidencia y planificación MCP de solo lectura. Los límites I/O y bindings siguen siendo explícitos; un resultado estructural True no prueba corrección semántica. La integración debe evaluarse contra el código actualmente fusionado, no contra el estado histórico de PR #60.
- La inferencia neuronal del código original no debe confundirse con el razonamiento recursivo ARKEA. Son mecanismos distintos que pueden cooperar: ARKEA formula/descompone y evalúa propuestas; los modelos neuronales ofrecen estimaciones/inferencias con métricas y evidencia; PER gobierna identidad, versiones, autorización y persistencia.
- No se migrarán RootCID, CIDs históricos ni registros antiguos mediante reescritura. Las nuevas representaciones serán adaptadores/versiones nuevas, conservando los originales.
- No se declara disponible una UI completa, un runtime general de modelos neuronales distribuidos, aprendizaje federado validado ni ejecución autónoma de aplicaciones hasta que existan implementaciones y pruebas end-to-end.

## Orden seguro de implementación

1. **Contrato y paridad:** documentar modelos, primitivas, rutas de datos, límites de autoridad y diferencias entre original, PER y ARKEA. Este documento inicia esa fase.
2. **Modelo de dominio no invasivo:** especificar entidades y artefactos para modelos computacionales, topologías, pesos, conjuntos de datos, ejecuciones y métricas; definir CIDs, versiones e invariantes sin cambiar el commit path.
3. **Adaptadores de consulta y panel:** exponer exploración de red, entidades, datos, modelos y trazas con APIs de solo lectura; verificar que la UI no pueda mutar estado.
4. **Propuestas y ejecución controlada:** integrar operaciones de modelo como propuestas Gene con capabilities específicas y commits PER; pruebas de rechazo, stale version y rollback.
5. **Distribución:** ejecutar pruebas entre nodos reales para disponibilidad de artefactos, autorización, transferencia, inferencia y reconciliación; no inferir resultados de pruebas in-process.
6. **Promoción gradual:** solo después de tres ciclos de verificación (tests, race/vet y pruebas de integración/recuperación según el alcance), abrir PRs pequeños y separados.

## Criterios de no-regresión

- Los tests existentes de PER, recuperación, sincronización, autoridad, LispAI, Mind/Zyrion y ARKEA deben seguir pasando.
- Una propuesta rechazada no cambia estado, versión, historia ni cabeza de entidad.
- Toda escritura de modelo, entrenamiento o aplicación usa el mismo límite de transición.
- Los datos de origen y los resultados conservan CIDs, RootCID, versión, actor/capability y procedencia.
- Un fallo de red no convierte anuncios en disponibilidad ni invalida la historia local confirmada.
- La UI y MCP no aceptan RootCID/version arbitrarios cuando el servidor puede resolverlos desde la entidad autenticada.
- Las capacidades declaradas en AOS o LispAI nunca se convierten automáticamente en permisos.

## Primer entregable y alcance histórico

Esta sección describe el alcance de la primera entrega documental de la integración. Ya no describe el estado completo de `main`: las capacidades de modelos computacionales, checkpoints de ejecución y proyección ARKEA fueron añadidas posteriormente y se resumen a continuación.


## Estado de implementación — 20 de diciembre de 2026

La secuencia ya no está en la fase de documentación solamente:

1. **Fuentes originales preservadas:** research/original-prismatec/main.go, index.html y Manual Creacion IA.docx permanecen como referencia histórica sin ejecutarse dentro del nodo.
2. **Simbiosis PER + ARKEA:** integrada en main mediante PR #98. ARKEA dispone de abstracción recursiva, razonamiento, MCP acotado y memoria/grafo intelectual persistente respaldado por PER.
3. **Modelos computacionales en PER:** PR #99 incorporó topología de nodos, sinapsis, pesos, activaciones, digest y revisiones como estado versionado de la entidad. La escritura requiere model:write y RequestTransition.
4. **Proyección de modelos en ARKEA:** PR #100 añade la importación incremental de modelos confirmados al grafo intelectual. La proyección conserva RootCID, revisión, digest, versión PER observada y referencias CID de evidencia. Las versiones anteriores del grafo no se sobrescriben.

### Brechas que permanecen abiertas

- La proyección al grafo no ejecuta neuronas ni calcula inferencias.
- No hay todavía entrenamiento Hebbiano/supervisado reproducible ni actualización de pesos a partir de observaciones.
- No existe ejecución neuronal distribuida entre nodos ni protocolo de selección/verificación de ejecutores.
- El panel ya incorpora inspección del grafo ARKEA, topología computacional, evaluación feed-forward local, vista previa neuronal e identidad/autoridad RootCID verificada. La vista de grafo y su historial son de solo lectura; aún no existe edición autorizada del grafo desde el panel.
- Las primitivas del LispAI original todavía deben reconciliarse una a una con el intérprete actual y con los contratos AOS/Gene. No se restaurará el evaluador monolítico antiguo ni sus efectos directos sobre red/almacenamiento.

La siguiente integración funcional debe conectar el panel y MCP con consultas del grafo ARKEA y del dominio de modelos, en modo de lectura primero. Después se podrá introducir ejecución de inferencia como operación explícita, con entradas versionadas, capacidades, resultado verificable y evidencia, sin convertir un resultado de modelo en una verdad o permiso.


## Estado de semántica neuronal — 21 de diciembre de 2026

El runtime incluye `ComputationalModel`, `ComputationalExecution` y `AdvanceComputationalExecution`. El primero valida y versiona topología y pesos; el segundo fija una revisión de modelo y conserva el estado dinámico recuperable; el tercero calcula un paso síncrono determinista de una red simplificada de integración y disparo.

El campo `ComputationalActivation` admite `identity`, `sigmoid`, `tanh` y `relu`, pero el motor de pasos actual no lo consulta. Por ello, las activaciones declaradas todavía no determinan la salida del motor. No describir esta capacidad como inferencia convencional con sigmoid/tanh/ReLU operativas.

El paso actual integra potencial, aplica fuga, umbral y refractario, propaga pulsos ponderados y preserva causalidad/TTL. No aprende pesos, no calcula gradientes ni demuestra aprendizaje Hebbiano o supervisado. La vista previa del panel/MCP es de solo lectura; no equivale a confirmar automáticamente el checkpoint mediante `RequestTransition`.

La próxima validación debe recorrer el ciclo completo: crear modelo y ejecución con capabilities, avanzar, confirmar checkpoint mediante `RequestTransition`, cerrar el proceso, recuperar la entidad/ejecución y continuar desde el estado confirmado. Después deben añadirse pruebas de semántica para las activaciones o retirarse/renombrarse ese campo si se decide mantener exclusivamente el modelo integrate-and-fire. Esa decisión no debe tomarse por documentación solamente.


## Auditoría del grafo ARKEA en el panel

La integración `feat/arkea-graph-audit-explorer` amplía la inspección de solo lectura con un resumen verificable del historial append-only del grafo:

- La secuencia de eventos se reconstruye desde el manifiesto confirmado en el estado de la entidad PER.
- Cada evento se valida contra su CID, digest, RootCID, secuencia y enlace al evento anterior antes de exponerse.
- El panel muestra identificadores de evento/CID, secuencia, fecha, tipo, referencia al evento anterior y cantidades de objetos, relaciones y derivaciones modificados.
- La respuesta presenta como máximo los 200 eventos más recientes; informa el total validado y si la vista está truncada. La validación de la cadena completa no se limita a esos 200 elementos.
- Esta superficie no agrega permisos ni una ruta de escritura. La edición del grafo requiere resolver primero el ciclo de firma de propuestas RootCID-scoped desde una identidad de propietario/delegado y mantener `RequestTransition` como único commit.
