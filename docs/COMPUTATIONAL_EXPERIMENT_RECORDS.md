# Registros reproducibles de inferencia, ejecución y entrenamiento

Estado: contrato de investigación en implementación incremental. El registro durable de evaluación feed-forward está implementado en la rama de trabajo, pendiente de ejecución de pruebas y revisión. No habilita entrenamiento ni inferencia neuronal distribuida.

## 1. Punto de partida verificado

La integración actual ya dispone de cuatro piezas distintas:

- `ComputationalModel`: topología y pesos versionados, con digest canónico y linaje de revisiones.
- `EvaluateComputationalModel`: evaluación feed-forward local, pura y de solo lectura; produce entradas, salidas, traza y digest.
- `ComputationalExecution` + `AdvanceComputationalExecution`: checkpoint dinámico y paso integrate-and-fire determinista; el checkpoint puede proponerse a PER con `model:execute`.
- ARKEA: importa modelos al grafo intelectual y expone resúmenes de ejecuciones; la inspección actual es read-only.

Hay dos huecos concretos: el resultado de evaluación feed-forward no se persiste como evidencia PER y el endpoint de vista previa del paso neuronal devuelve un checkpoint candidato sin confirmarlo. No existe aún un contrato de entrenamiento.

## 2. Invariantes que no se negocian

1. RootCID de PER continúa siendo la identidad propietaria. No crear una identidad de experimento o de modelo que compita con ella.
2. Todo registro durable se incorpora mediante `Entity.RequestTransition`; ninguna API del panel escribe directamente en el almacén.
3. Separar definición de modelo, checkpoint de ejecución, resultado de evaluación y propuesta/resultado de entrenamiento.
4. Cada registro referencia exactamente la revisión y el digest del modelo utilizado. Una revisión posterior no reinterpreta resultados anteriores.
5. ARKEA puede indexar, relacionar, comparar y cuestionar evidencias; no puede convertir una salida en verdad ni autorizar cambios de pesos.
6. Las referencias CID no prueban por sí solas disponibilidad, autenticidad ni validez del contenido. Verificar cada bloque al leerlo.
7. No llamar «distribuida» a una evaluación local ni «entrenamiento» a una inferencia o a un cambio manual de pesos.
8. No reinterpretar modelos v1 ni cambiar sus digests. Cada semántica matemática nueva debe tener identificador y versión explícitos.

## 3. Registro de evaluación feed-forward

Tipo inmutable `ComputationalEvaluationRecord` implementado en `runtime/computational_evaluation_record.go`. Incluye ID, referencia exacta al modelo y su snapshot, resultado completo y digest del registro. La validación vuelve a ejecutar el modelo fijado y compara la estructura completa del resultado.

| Campo | Significado |
|---|---|
| Campo implementado | Significado |
|---|---|
| `schema_version` | Versión del contrato del registro |
| `id` | Identificador append-only dentro del RootCID propietario |
| `model_id`, `model_revision`, `model_digest` | Referencia exacta al modelo evaluado |
| `model_snapshot` | Definición completa del modelo fijada para recuperar evidencia histórica |
| `result` | Entradas, salidas, traza y digest devueltos por el evaluador puro |
| `content_digest` | Digest SHA-256 del registro completo, excluyendo este propio campo |

El registro actual todavía no incluye CID externos de datasets ni una declaración explícita de versión de motor/perfil numérico. Esos campos quedan reservados para una evolución versionada del contrato; no deben suponerse presentes ni inventarse al proyectar los resultados en ARKEA.

La evaluación sigue siendo una función pura. `ComputationalEvaluationRecordProposal` propone añadir el registro al borrador de transición PER. La escritura requiere la capability independiente `model:evaluation:record`; no amplía `model:execute` ni `model:write`. La operación es append-only por ID, y el registro conserva el snapshot exacto del modelo para que una revisión futura no invalide ni reinterprete evidencia histórica.

## 4. Registro de paso neuronal

El resultado de `AdvanceComputationalExecution` debe poder persistirse junto al checkpoint siguiente, no solo devolverse como preview.

El registro debe fijar:

- RootCID y versión PER de origen;
- ID de ejecución, revisión/digest del checkpoint padre;
- ID/revisión/digest de modelo fijado dentro del checkpoint;
- identificador/versionado del motor integrate-and-fire;
- paso anterior y paso siguiente;
- digest del checkpoint siguiente;
- IDs de pulsos consumidos, descartados por refractario y emitidos;
- neuronas disparadas y disparos sin atribución;
- digest del resultado del paso y CIDs de evidencia.

La transición debe confirmar atómicamente el checkpoint y su registro. Si falla autorización, versión esperada, validación o persistencia, ninguno de los dos queda visible. Una preview de checkpoint aportada por el cliente debe seguir marcada como no verificada hasta recuperarse y validarse contra una historia PER.

## 5. Contrato futuro de entrenamiento

El entrenamiento no se implementa en esta etapa. Primero se exige un protocolo reproducible con:

- `algorithm_id` y versión inmutables;
- objetivo y función de pérdida definidos matemáticamente;
- dataset CID, esquema, particiones y procedencia;
- política explícita para etiquetas, muestras excluidas y datos faltantes;
- parámetros, hiperparámetros, límites y criterio de parada;
- semilla y generador pseudoaleatorio versionados si existe aleatoriedad;
- digest del modelo inicial y del modelo candidato;
- métricas antes/después, por partición y agregadas;
- historial de actualizaciones o evidencia suficiente para reproducirlas;
- límites de peso y validación de topología;
- identidad del actor solicitante y autorización de commit.

El algoritmo genera un candidato aislado; nunca muta el modelo activo. El candidato debe ser una revisión siguiente con `PreviousDigest` igual al digest del modelo inicial. El registro y el nuevo modelo se confirman juntos mediante una transición PER autorizada. Un booleano «éxito» declarado por el solicitante no es evidencia de aprendizaje correcto.

La capability de entrenamiento debe ser explícita y separada de la ejecución. El control de autoridad decide quién puede solicitar/confirmar el cambio; el protocolo científico decide si el resultado satisface los criterios declarados. Ninguno sustituye al otro.

## 6. Proyección ARKEA

ARKEA importa los registros como objetos de evidencia relacionados, no como hechos privilegiados:

- `computational-model` → `computational-evaluation`;
- `computational-model` → `computational-execution` → `execution-step`;
- `computational-model` inicial → `training-experiment` → `computational-model` candidato.

Cada relación conserva RootCID, versión PER, digests y CIDs de origen. La proyección es idempotente por digest y append-only. Una evaluación puede apoyar, contradecir o dejar indeterminada una hipótesis; no debe elevar automáticamente una hipótesis a verdad. Las métricas se muestran con el protocolo y la muestra de evaluación que las produjo.

El panel debe distinguir al menos: `preview-only`, `locally-evaluated`, `persisted-unverified-authority`, `persisted-strictly-verified` y `reproducibility-confirmed`. El último estado solo se concede después de repetir el cálculo desde los artefactos fijados y comparar digests.

## 7. Puertas de aceptación

### Contrato y seguridad

- Canonicalización estable de todos los campos y rechazo de campos desconocidos.
- Digest inválido, linaje roto, modelo inexistente o CID no verificable: rechazo explícito.
- Capability ausente, actor no autorizado y versión obsoleta: rechazo sin mutación.
- Persistencia atómica de modelo/checkpoint + registro.
- Recuperación estricta respeta RootCID, claves confiables y anclas; nunca cae a modo legacy silenciosamente.
- Inspección ARKEA no puede escribir ni convertir una proyección en autoridad.

### Reproducibilidad

- Vectores de referencia congelados antes de medir.
- Repetir cada evaluación/paso desde los mismos artefactos y comparar resultado y digest.
- Reordenar arrays JSON no altera el digest cuando el contrato define orden canónico.
- Ejecutar en amd64 y arm64; cualquier divergencia se documenta y bloquea la afirmación de reproducibilidad portable.
- Separar determinismo matemático local de equivalencia entre hardware, versiones de runtime y motores.
- Medir tiempo, asignaciones y tamaño de evidencia con cargas pequeñas, medias y límites definidos.

### Integración y recuperación

- Ciclo completo: crear modelo → evaluar/avanzar → registrar → cerrar almacén → recuperar RootCID → verificar evidencia → reproducir → comparar digest.
- Ejecutar el ciclo tres veces; incluir `go test ./...`, `go test -race ./...`, `go vet ./...`, builds estáticos amd64/arm64 y pruebas de interoperabilidad afectadas.
- No fusionar a `main` hasta que el conjunto aplicable esté verde y la documentación describa exactamente lo probado.

## 8. Orden de implementación recomendado

1. Implementar registro durable de evaluación feed-forward, porque el evaluador puro y su digest ya existen.
2. Persistir atómicamente el resultado del paso neuronal junto al checkpoint, sin cambiar la semántica integrate-and-fire.
3. Proyectar ambos tipos de evidencia en ARKEA y mostrarlos en el panel con estados honestos.
4. Diseñar y validar un primer algoritmo de entrenamiento con dataset de referencia y protocolo científico antes de habilitar mutaciones de pesos.
5. Solo después estudiar ejecución entre peers; primero demostrar recuperación y reproducibilidad local.

## 9. Fuera de alcance de esta propuesta

No cambia los motores existentes, no modifica pesos, no activa entrenamiento, no distribuye tareas por libp2p, no habilita nuevas capabilities, no altera configuraciones de nodos y no afirma resultados científicos. Es un contrato de trabajo para guiar una implementación incremental sin romper PER/ARKEA ni las ideas originales.
