

## Ejecutor de experimentos pareados 0.1

`arkea.RunPairedTrials` ejecuta implementaciones concretas mediante el contrato `CapabilityExecutor`:

- Cada tarea holdout contiene entrada congelada, perfil de presupuesto y límite temporal.
- La implementación base y la candidata reciben copias idénticas de los mismos bytes de entrada y el mismo límite temporal declarado.
- El ejecutor registra el resultado Zyrion, huella SHA-256 de la salida, capacidades declaradas como utilizadas y referencias a artefactos de evidencia.
- Los errores de ejecución no se convierten en éxito ni en falsedad: interrumpen la corrida y deben investigarse.
- Los ejecutores deben respetar la cancelación del contexto y no modificar la entrada.

Esto cierra una brecha del protocolo anterior: ya no es necesario inventar manualmente las observaciones para probar el flujo de ejecución. Sin embargo, el ejecutor todavía no verifica la honestidad de las capacidades declaradas, la autenticidad de las evidencias ni la independencia de revisores. Esas garantías requieren aislamiento, captura verificable de recursos y artefactos, y revisión externa.

Las pruebas automatizadas del ejecutor usan implementaciones controladas para verificar paridad de entradas, presupuestos, huellas y propagación de errores. No son resultados experimentales de ARKEA ni evidencia de novedad intelectual. El experimento científico real debe utilizar implementaciones de baseline y candidata previamente congeladas y tareas holdout cuya reserva pueda auditarse.


## Motores intelectuales recursivos (RIE) 0.1

ARKEA introduce un registro de contratos de motores intelectuales:

- Cada motor declara naturaleza intelectual, versión, capacidades, entradas requeridas, salidas, restricciones y referencias de evidencia.
- La selección exige coincidencia exacta de naturaleza y cobertura de entradas, salidas y capacidades.
- No se utilizan puntuaciones de similitud ni sustitución semántica implícita.
- La selección es una evaluación de compatibilidad; no instancia código ni crea un motor nuevo.
- En esta etapa existe un contrato para seleccionar motores registrados. La generación autónoma de implementaciones especializadas todavía no está implementada.

## Interfaz MCP nativa 0.1

Se incorpora `arkea/mcp` y el ejecutable `cmd/arkea-mcp`. El servidor utiliza transporte stdio con mensajes JSON-RPC delimitados por línea y expone:

- `arkea.describe`: describe naturaleza, capacidades y límites.
- `arkea.reason`: ejecuta razonamiento relacional acotado sobre hechos y reglas explícitos.
- `arkea.generate_candidate`: propone una candidata provisional de abstracción.

El servidor no expone herramientas para commit PER, transferencia de custodia, modificación de entidades ni autorización. Las herramientas de razonamiento y generación son propuestas sin efectos persistentes.

El servidor es una primera implementación MCP mínima y acotada, no una certificación completa de conformidad con todas las capacidades opcionales del protocolo. La autenticación/autorización de clientes, transporte HTTP remoto, negociación avanzada, notificaciones de progreso y aislamiento de herramientas quedan fuera de esta etapa. El transporte stdio debe ejecutarse bajo el control del host MCP; no debe exponerse directamente a una red no confiable.

Un modelo conectado puede solicitar operaciones, pero su identidad de modelo o sesión MCP no se convierte en identidad PER ni en autoridad sobre un organismo digital.


### Conexión desde un host MCP

Desde la raíz del repositorio, el proceso stdio puede iniciarse con:

```sh
go run ./cmd/arkea-mcp
```

El host MCP debe configurarlo como proceso hijo y mantener stdin/stdout reservados al protocolo; los diagnósticos del proceso se envían a stderr. El cliente no debe exponer el proceso directamente a una interfaz de red.

La selección de motores de RIE se ofrece como herramienta `arkea.select_engine`. En esta versión el conjunto de descriptores se entrega en cada solicitud: todavía no existe un registro persistente y versionado de motores ni generación automática de implementaciones especializadas. La herramienta verifica compatibilidad declarada, no la corrección interna del código que implementa el motor.


## Protocolo de cooperación intelectual ARKEA (ACIP) 0.1

ACIP permite recibir y evaluar contribuciones de modelos externos sin convertir su salida en conocimiento incorporado por defecto.

### Estados separados

- `received`: aporte recibido como afirmaciones declaradas.
- `accepted`: las tres dimensiones de validación respaldan el aporte dentro de sus contextos.
- `rejected`: al menos una dimensión lo contradice.
- `indeterminate`: la evidencia o evaluación no permite decidir.
- `superseded`: la versión padre cambió o el aporte expiró antes de evaluarse.

Una contribución aceptada sigue siendo una propuesta. `arkea.propose_integration` produce un artefacto revisable que exige aprobación PER; no ejecuta una transición ni modifica una entidad.

### Procedencia y evidencia

El origen externo registra proveedor, modelo y sesión declarados. Estos campos no autentican criptográficamente la identidad del modelo. Las afirmaciones recibidas se mantienen separadas de las referencias de evidencia aportadas. Una afirmación de un modelo no se convierte en evidencia por el hecho de ser recibida por MCP.

### Herramientas MCP

- `arkea.submit_contribution`: recibe una contribución con identidad padre, versión, origen declarado, afirmaciones y referencias de evidencia.
- `arkea.evaluate_contribution`: solicita evaluación a un evaluador local confiable configurado en el servidor. El cliente MCP no puede enviar sus propias evaluaciones ni aprobar su contribución. El evaluador local obtiene la versión padre actual directamente de una fuente PER confiable; el cliente MCP no puede declarar esa versión.
- `arkea.get_contribution`: recupera el estado y la procedencia.
- `arkea.propose_integration`: prepara una propuesta para revisión y aprobación mediante PER.

### Límites de 0.1

El registro de cooperación es local, en memoria y limitado por capacidad; no sobrevive al reinicio del proceso. No autentica proveedores, modelos, revisores ni evidencia externa. El servidor MCP predeterminado no configura un evaluador confiable; por ello, la herramienta de evaluación rechaza solicitudes hasta que la aplicación anfitriona inyecte un evaluador local de confianza. La versión padre actual la resuelve el evaluador local desde una fuente PER confiable, nunca desde argumentos del cliente MCP. La API de evaluación interna no debe exponerse directamente a clientes externos. No hay aprendizaje automático de parámetros ni incorporación persistente automática. La integración efectiva sigue dependiendo de una transición PER autorizada fuera de estas herramientas.

ACIP establece un flujo de gobernanza intelectual, no una prueba de inteligencia general ni de novedad científica.


## ACIP persistente sobre PER 0.2

La implementación persistente usa dos niveles de compromiso:

1. Cada recepción o evaluación se serializa como un bloque inmutable en el almacén content-addressed de PER. Cada bloque enlaza el CID y el identificador del evento anterior.
2. ARKEA solicita a `Entity.RequestTransition` que actualice el CID de cabeza y el contador del registro ACIP. Solo después de que PER confirme esa transición el nuevo evento pasa a ser parte del estado recuperable del registro.

Si la escritura del bloque tiene éxito pero la transición PER falla, el bloque queda sin referencia desde la cabeza y no se considera conocimiento registrado. El historial de transiciones PER conserva la evolución de la cabeza; la cadena de eventos ACIP conserva la evolución semántica de cada contribución. La recuperación verifica CID, digest del evento, enlaces, contador y proyección actual antes de devolver contribuciones.

La integración no se produce al aceptar una contribución. El registro persistente conserva recepción y evaluación; la propuesta sigue siendo un artefacto revisable. La incorporación de conocimiento a otra entidad requiere una transición PER autorizada independiente.

### Configuración del servidor MCP persistente

`cmd/arkea-mcp` requiere estas variables de entorno:

- `ARKEA_STORE_PATH`: ruta local del almacén Pebble/IPFS de PER.
- `ARKEA_ROOT_CID`: identidad estable de la entidad-registro ARKEA.
- `ARKEA_ACTOR_ID`: actor local configurado como propietario de la entidad-registro.
- `ARKEA_ACIP_CAPABILITY`: opcional; por defecto `acip:append`.

El ejecutable recupera la entidad mediante `RecoverEntity` y conecta ACIP al almacén local. La identidad del actor queda fijada por el proceso anfitrión; los clientes MCP no pueden escogerla. No se configura un evaluador confiable por defecto: recepción y consulta quedan disponibles, pero la evaluación falla cerrada hasta que la aplicación anfitriona inyecte un evaluador local que verifique evidencia y versión padre. El transporte sigue siendo stdio y no debe exponerse directamente a una red.

El almacén es local y de un solo proceso propietario por ruta Pebble. El uso de bloques CID no implica por sí mismo replicación global de IPFS ni disponibilidad distribuida.


## Interpretación semántica nativa y descubrimiento de reglas 0.1

ARKEA incorpora dos operaciones experimentales expuestas también por MCP:

- `arkea.interpret`: convierte cláusulas declarativas de una gramática nativa acotada en afirmaciones semánticas tipadas. La primera implementación reconoce construcciones declarativas sencillas en español e inglés (identidad/clasificación, posesión, causalidad y relación). Conserva polaridad, cuantificador cuando está expresado en la forma admitida, referencias de evidencia y texto no interpretado. Una afirmación interpretada recibe Zyrion Indeterminate: comprender lo que se afirma no demuestra que sea verdadero.
- `arkea.discover_rules`: induce hipótesis de transitividad para predicados relacionales a partir de cadenas observadas. Exige soporte mínimo configurable, conserva ejemplos y evidencia, y marca una hipótesis contradicha cuando existe evidencia negativa explícita para una conclusión predicha.

Los resultados son candidatos intelectuales, no reglas instaladas. La ausencia de contraejemplos en una muestra finita no prueba una regla universal. La inducción 0.1 no descubre todavía familias arbitrarias de reglas, causalidad general, excepciones complejas ni reglas a partir de texto libre. La interpretación 0.1 no es comprensión irrestricta: construcciones fuera de la gramática declarada quedan en `unresolved` en vez de ser completadas por conjetura.

La arquitectura deja un contrato `NaturalLanguageInterpreter` sustituible por motores RIE especializados. El motor nativo actual proporciona un punto de partida reproducible y verificable, no una afirmación de comprensión humana general.

### Criterio de avance

La siguiente etapa debe ampliar la interpretación composicional (negación, cuantificadores, modalidad, condicionales, referencias y contexto discursivo), y la inducción debe contrastar hipótesis con observaciones nuevas, contraejemplos y condiciones de aplicación. La incorporación de reglas seguirá requiriendo validación independiente y autorización PER; ningún cliente MCP puede convertir por sí mismo una hipótesis en conocimiento comprometido.

## Primer benchmark ejecutable de composición condicional 0.1

`arkea.RunConditionalPathBenchmark` ejecuta dos implementaciones concretas sobre tareas congeladas y pareadas:

- Baseline: reconoce relaciones directas y evalúa su valor Zyrion.
- Candidata: utiliza el mismo reconocimiento de hechos y la evaluación ternaria, y añade clausura relacional recursiva mediante `Reason`.
- Ambas reciben los mismos bytes de entrada y el mismo presupuesto temporal declarado por tarea.
- El runner registra huellas de entrada/salida, capacidades declaradas y referencias de evidencia.
- La ausencia de una relación directa produce Indeterminate en el baseline; no se convierte en False por falta de observación.
- Sin revisores independientes, el reporte final permanece Inconclusive aunque la candidata resuelva las tareas y el baseline no pueda determinar el resultado.

La prueba automatizada utiliza tres cadenas de longitudes distintas y ejecuta ambas implementaciones reales del benchmark. Verifica que la candidata deriva la relación transitiva y que el protocolo conserva la incertidumbre del baseline. Es una demostración reproducible de composición recursiva acotada, no de una capacidad intelectual general ni de novedad científica. Las tareas están incluidas en el código de prueba, por lo que no constituyen un holdout secreto ni una evaluación externa independiente.

La siguiente validación científica debe congelar implementaciones y tareas fuera del repositorio de desarrollo, usar un conjunto holdout custodiado por un tercero, capturar evidencia verificable de ejecución y obtener revisiones independientes autenticadas. Solo entonces podrá evaluarse una afirmación de novedad más fuerte.

## Especialización ejecutable de hipótesis 0.1

`SpecializeDiscoveredRule` convierte una hipótesis de transitividad inducida en un artefacto ejecutable especializado:

- Solo acepta hipótesis indeterminadas, sin contraejemplos explícitos y con un umbral mínimo de cadenas observadas.
- Verifica que la regla tenga la forma binaria de transitividad actualmente soportada.
- Vincula la regla, dos o más capacidades fuente y referencias de evidencia en una huella SHA-256 determinista.
- Produce un contrato RIE de naturaleza relacional con entradas, salidas, restricciones y procedencia declaradas.
- El motor especializado ejecuta la regla ligada mediante el razonador recursivo, sobre un RootCID y versión observados por el solicitante.
- La incertidumbre de la hipótesis se combina con cada conclusión mediante Zyrion AND. Premisas verdaderas no convierten una regla no validada en conclusiones verdaderas.
- El descriptor se devuelve mediante copia defensiva. La ejecución no modifica ni autoriza transiciones PER.
- La hipótesis conserva valor Zyrion Indeterminate; compilarla para ejecución no demuestra que sea universalmente válida.

La operación MCP `arkea.specialize_and_reason` permite que un modelo externo solicite la especialización y ejecute el motor en una misma llamada. No existe todavía un almacén persistente de motores especializados ni síntesis arbitraria de código. Esta etapa implementa especialización estructural acotada (partial evaluation) de una regla descubierta, no generación autónoma general de algoritmos.

La prueba verifica que una regla inducida se convierte en un motor reproducible, que el motor deriva una relación nueva sobre hechos de entrada, que mantiene el RootCID/versión declarados y que una hipótesis contradicha o insuficientemente respaldada no puede especializarse.


## Inducción relacional composicional 0.2

Se añade `arkea.DiscoverCompositions` y la herramienta MCP `arkea.discover_compositions`. A diferencia de la inducción de transitividad 0.1, esta operación puede proponer reglas binarias con tres predicados diferentes:

`p(x,y) AND q(y,z) => r(x,z)`

La hipótesis solo se genera cuando los dos enlaces y la relación entre sus extremos aparecen como observaciones positivas. Cada ejemplo conserva las tres observaciones y sus referencias de evidencia. Las observaciones negativas explícitas para la relación de salida se conservan como contraejemplos y marcan la hipótesis como contradicha. Una conclusión ausente no se interpreta como falsa.

El descubrimiento está acotado a 2048 hechos por solicitud, umbral mínimo de soporte configurable y máximo de candidatos. El soporte cuenta caminos observados distintos, no evidencia estadísticamente independiente. La operación descubre composiciones relacionales binarias; no implica que haya descubierto reglas arbitrarias, causalidad ni leyes universales. Los resultados siguen siendo hipótesis y no se instalan automáticamente.

Ejemplo de forma posible: `owns(x,y) AND located-in(y,z) => eligible-for(x,z)`. La observación repetida de esta estructura puede sugerir una regla candidata, pero no prueba que sea válida fuera de los casos observados. La ausencia de evidencia no se transforma en negación.


## Especialización ejecutable de composiciones 0.1

`SpecializeCompositionHypothesis` convierte una hipótesis composicional binaria entre predicados distintos en un motor especializado que reutiliza el razonador relacional:

- Solo acepta hipótesis indeterminadas y sin contraejemplos explícitos.
- Comprueba la estructura `p(x,y) AND q(y,z) => r(x,z)` y valida cada ejemplo contra sus tres predicados y extremos.
- Verifica que el soporte declarado coincida con los ejemplos distintos y que la procedencia de evidencia esté completa.
- Exige capacidades fuente y un umbral mínimo de soporte; produce una huella SHA-256 determinista y un descriptor RIE con capacidades, entradas, salidas, restricciones y procedencia.
- Ejecuta la regla sobre hechos nuevos, con RootCID y versión observados. La hipótesis continúa en Zyrion Indeterminate y esa incertidumbre se combina con las conclusiones derivadas.
- La herramienta MCP `arkea.specialize_composition_and_reason` permite solicitar especialización y ejecución en una llamada. No modifica entidades PER ni instala motores persistentemente.

Las pruebas cubren ejecución con relaciones no presentes en los ejemplos de inducción, rechazo de hipótesis contradichas o con soporte insuficiente, rechazo de ejemplos/procedencia manipulados, huella determinista e invocación MCP. La ejecución demuestra que el mecanismo aplica una regla candidata a datos nuevos; no demuestra que la regla sea universal ni autentica externamente los CIDs citados.


## Investigación activa y planificación de consultas 0.1

`PlanActiveInquiries` convierte hipótesis composicionales indeterminadas en una agenda acotada de observaciones discriminantes:

- Si las premisas de una hipótesis predicen una relación aún no observada, propone una consulta para comprobar esa predicción.
- Si la relación ya aparece como verdadera, propone buscar activamente un contraejemplo, evitando que el proceso acumule solo confirmaciones.
- Si existe evidencia explícita falsa para la conclusión, no genera una consulta de confirmación para ese caso.
- Si una premisa o conclusión permanece indeterminada, conserva la incertidumbre y solicita observación; no transforma la ausencia de datos en falsedad.
- Cada pregunta conserva los caminos de premisas, los identificadores de hipótesis y las referencias de evidencia que motivaron su generación.
- Los identificadores y el plan son deterministas para entradas equivalentes; las cantidades de hipótesis, hechos y preguntas están limitadas.

La herramienta MCP `arkea.plan_active_inquiries` expone la planificación. Esta operación no ejecuta experimentos, no verifica la autenticidad de las observaciones, no decide qué fuente externa es confiable y no modifica entidades PER. La ejecución y evaluación de experimentos continúa separada en `CapabilityExecutor`, `RunPairedTrials` y `EvaluateExperiment`.

Esta fase introduce investigación activa acotada, no autonomía científica general. Todavía no selecciona automáticamente sensores, fuentes de datos, experimentos físicos ni presupuestos; tampoco demuestra causalidad. El siguiente paso será recibir resultados observacionales con procedencia verificable, actualizar el estado de hipótesis sin borrar contradicciones y evaluar los resultados con separación entre datos de descubrimiento y validación.


## Reassessment from new observations 0.1

`ReassessCompositionHypothesis` takes one previously discovered composition hypothesis and a bounded set of new, provenance-bearing observations. It reconstructs the evidence context and re-runs the same rule induction against the combined facts.

- Only explicit `True` facts can contribute positive support. `Indeterminate` premises or conclusions do not count as positive examples.
- Explicit `False` conclusions are retained as counterexamples when they contradict a previously observed positive path.
- Missing observations remain missing; they are not converted into negative facts.
- The original rule identity is retained. The result reports the previous status/value, new evidence references, observation count and whether the hypothesis changed.
- A contradicted hypothesis remains contradicted when its counterevidence is present in the reconstructed evidence context.
- The operation is deterministic and bounded to 2048 combined facts; it does not authenticate evidence or persist the update.

MCP exposes this operation as `arkea.reassess_hypothesis`. This closes the computational loop from an inquiry response to a revised hypothesis, but it is not yet persistent learning. Evidence authentication and the authorized PER transition needed to retain an intellectual-state revision remain separate responsibilities.


## Memoria intelectual persistente de ARKEA sobre PER 0.1

`PERIntellectualMemory` introduce continuidad recuperable para hipótesis de composición:

- Cada hipótesis se registra como una primera revisión comprometida, identificada por el RootCID de la abstracción que mantiene esa memoria.
- Cada reevaluación posterior debe partir exactamente de la última revisión comprometida. La operación vuelve a ejecutar `ReassessCompositionHypothesis` sobre las observaciones retenidas y rechaza resultados alterados o inconsistentes.
- Las observaciones originales se conservan en cada revisión para permitir reproducción determinista. Las referencias CID se conservan como procedencia declarada; esta capa no autentica por sí misma el origen ni la verdad de los datos.
- Las revisiones se almacenan como bloques inmutables enlazados por CID. La cabeza y el contador solo se hacen visibles tras `Entity.RequestTransition` autorizado.
- Si se escribe el bloque y PER rechaza la transición, el bloque queda huérfano y no forma parte del estado intelectual comprometido.
- `RecoverEntity` recupera la cabeza PER; `PERIntellectualMemory` valida los enlaces, reconstruye las revisiones y vuelve a ejecutar cada reevaluación para comprobar que el resultado persistido coincide.
- El flujo no está expuesto como herramienta MCP de escritura. Los clientes MCP pueden proponer observaciones, pero no tienen una vía para confirmar revisiones intelectuales ni para concederse autoridad.

Esta versión conserva hipótesis de composición y sus reevaluaciones. No representa todavía toda la memoria intelectual de ARKEA: no persiste descriptores RIE, motores especializados, objetivos de investigación, preguntas activas ni abstracciones candidatas como un grafo intelectual unificado. Tampoco autentica evidencia externa, sincroniza globalmente memorias entre nodos ni resuelve bifurcaciones concurrentes. La garantía es la continuidad local de la cadena comprometida por PER, bajo la autoridad y el almacén configurados para esa abstracción.


## Cliente MCP interno de ARKEA 0.1

Se incorpora `arkea/mcp.Client` como primera capa del motor MCP interno. La implementación actual cubre descubrimiento de capacidades e invocación gobernada mediante un contrato de transporte inyectable:

- Ejecuta el handshake `initialize`, verifica la versión de protocolo declarada y obtiene `tools/list`.
- Registra identidad declarada del servidor, versión, capacidades y descriptores de herramientas. Solo consulta `tools/list` cuando el servidor anuncia esa capacidad; procesa cursores con límites de 128 páginas y 4096 herramientas, y rechaza cursores repetidos.
- Rechaza identidades incompletas, versiones no soportadas, esquemas de entrada que no sean objetos, herramientas duplicadas y grants dirigidos a herramientas no descubiertas.
- La invocación exige un grant local explícito para el par exacto servidor/herramienta. Las descripciones y esquemas publicados por el servidor no conceden permisos.
- Antes de invocar, verifica que los argumentos sean un objeto JSON y aplica validación superficial de campos requeridos, tipos de primer nivel y `additionalProperties=false` cuando se declara. Restricciones anidadas siguen siendo responsabilidad del servidor y no son tratadas como política de autorización.
- Normaliza la respuesta en una observación que conserva servidor, herramienta, ID local de invocación, contenido estructurado y marca de error.
- La observación es información externa no confiable. La identidad declarada del servidor no equivale a autenticación; los CIDs o referencias que devuelva no demuestran verdad semántica.
- El cliente no recibe referencias a entidades PER ni dispone de una operación para comprometer transiciones. Los resultados pueden alimentar posteriormente el flujo de evidencia, evaluación y memoria, pero no se convierten automáticamente en conocimiento.

### Límites de 0.1

La capa de transporte incluye una interfaz `Transport` y un adaptador de proceso stdio (`NewStdioTransport`) que ejecuta un binario directamente, sin shell, delimita mensajes JSON-RPC por línea, correlaciona respuestas, ignora notificaciones del servidor que aún no tienen consumidor y responde con `-32601` a solicitudes del servidor no soportadas. La cancelación de contexto termina la espera local y descarta la respuesta tardía; todavía no envía `notifications/cancelled` al servidor. El cierre concede hasta dos segundos para salida ordenada antes de terminar el proceso. Todavía no incluye Streamable HTTP, SSE, autenticación remota, almacenamiento persistente del registro de servidores, renovación de capacidades ni política dinámica de grants. La versión de protocolo se acepta por coincidencia exacta con `2025-11-25`. La validación local de JSON Schema es intencionalmente superficial y no sustituye la validación del servidor remoto.

Esta fase implementa descubrimiento y llamada MCP bajo permisos locales, incluyendo transporte stdio probado con un proceso hijo real; no es todavía un motor MCP autónomo completo. El siguiente incremento debe endurecer límites temporales y errores de transporte, y después incorporar transportes remotos y mecanismos de autenticación sin mezclar identidad de transporte con autoridad PER.


## Interpretación semántica de resultados MCP 0.1

`InterpretToolObservation` pasa los bloques de texto de una respuesta MCP por el intérprete nativo acotado de ARKEA:

- Conserva servidor, herramienta e identificador de invocación como procedencia declarada.
- Interpreta únicamente bloques de texto; no convierte imágenes ni payloads estructurados en afirmaciones mediante conjeturas.
- Las afirmaciones resultantes conservan polaridad, cuantificador, modalidad y Zyrion Indeterminate. Interpretar una frase externa no demuestra su verdad.
- Las cláusulas fuera de la gramática admitida permanecen en `Unresolved`; no se completan por inferencia libre.
- La conversión a `ReasoningFact` solo se permite para afirmaciones positivas, sin cuantificador explícito y con modalidad declarativa. Afirmaciones negativas o cuantificadas no se aplanan porque el tipo de hecho actual no conserva esas dimensiones.
- No se inventan CIDs de evidencia. El consumidor debe conservar el objeto `ToolInterpretation` junto a los hechos derivados para no perder procedencia.

Esta fase conecta la recepción MCP con la interpretación semántica nativa, pero no compromete observaciones en memoria PER ni autentica el servidor. La persistencia como observación de una consulta activa requiere una transición PER autorizada y será una capa separada.


## MCP → Active Inquiry → PER evidence bridge 0.1

The bridge mcp.PersistToolObservation connects an interpreted MCP tool result to an already committed, open ARKEA inquiry:

1. It resolves the named inquiry and rejects missing or terminal inquiries.
2. It interprets only MCP text blocks through ARKEA's bounded native language interpreter.
3. It currently accepts exactly one supported positive, unquantified, declarative assertion whose normalized statement exactly matches the inquiry target. Negative, quantified, modal, mismatched, or multiple assertions are not flattened into a lossy fact.
4. It preserves the complete MCP observation, structured content, interpretation, unresolved clauses, and language in one bounded content-addressed evidence block.
5. The evidence CID is added to an Indeterminate ReasoningFact; PERActiveInquiryMemory.ReceiveObservationWithEvidence commits the receipt event through RequestTransition.
6. The event retains the configured server ID as declared source metadata. The CID provides integrity and retrieval, not server authentication or truth.
7. Observation identity is deterministic from inquiry, configured server ID, invocation ID, and tool name. Repeating the same delivery is idempotent; reusing the invocation identity with changed content conflicts.

The source block is written before the PER transition. If PER rejects the transition, that block can remain unreferenced and is not part of the recoverable inquiry state. The bridge does not assess the observation, authenticate the server, revise a hypothesis, or grant an MCP server PER authority. Assessment and explicit consumption remain separate lifecycle steps.

Current limits: one semantic assertion per persisted MCP result; text-only interpretation; 128 KiB maximum complete evidence envelope; local stdio transport only. A future extension may split multi-assertion results into individually identified observations, but only with explicit mapping and all-or-nothing or resumable batch semantics.


## Planificación de investigación MCP 0.1

`BuildToolResearchPlan` y `Client.PlanResearch` comparan una consulta activa con las capacidades MCP descubiertas localmente:

- La consulta combina sujeto, predicado, objeto y rationale; las capacidades comparadas son nombre, descripción y nombres de argumentos declarados.
- La puntuación léxica es determinista y explicable mediante los términos coincidentes. No es comprensión semántica general ni demuestra que una herramienta pueda responder correctamente.
- Solo una concesión local explícita para el par servidor/herramienta permite que una capacidad sea seleccionable. Los metadatos publicados por el servidor no crean permisos.
- Un empate entre capacidades autorizadas conserva el estado ambiguo; si no hay grant, el resultado es `permission-required`; si no hay coincidencias, `no-match`.
- El plan incluye el contrato de argumentos declarado, pero no inventa valores ni invoca herramientas. Toda selección requiere revisión explícita.

La herramienta MCP `arkea.plan_mcp_research` expone esta función a través de un `ResearchPlanner` inyectado por el proceso local de confianza. El cliente MCP solo aporta un `question_id`; el llamador no puede suministrar descriptores de herramientas, grants ni reemplazar el resolver de consultas. Sin un planificador local configurado, la herramienta falla cerrada.

`PERInquiryResearchPlanner` conecta el resolver con `PERActiveInquiryMemory`: busca el identificador entre los registros recuperables, solo acepta consultas pendientes y utiliza el registro/grants locales del `Client` inyectado. El proceso configura el puente con `NewPERInquiryResearchPlanner` y lo entrega a `NewServerWithResearchPlanner` (o al constructor combinado con ACIP). El adaptador falla cerrado ante consultas inexistentes, terminales o errores de lectura. Todavía no ejecuta la herramienta seleccionada. La invocación autorizada, la validación completa de argumentos, la recepción de evidencia y la evaluación siguen siendo pasos separados.
