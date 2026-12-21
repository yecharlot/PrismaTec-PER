# Estado dinámico de ejecución neuronal en PER

## Separación de responsabilidades

El modelo computacional (ComputationalModel) define la topología y los pesos de una revisión. Una ejecución (ComputationalExecution) conserva un checkpoint dinámico recuperable. No se mezclan en la misma estructura ni comparten contador de revisión.

La ejecución queda subordinada a la misma entidad PER y RootCID. Su creación y cada checkpoint son propuestas que solo pueden confirmarse mediante Entity.RequestTransition con la capability model:execute. El módulo no ofrece escritura directa ni crea una autoridad paralela.

## Contenido del checkpoint

Cada ejecución versionada incluye:

- ID estable de ejecución, ID de modelo y revisión;
- digest y copia inmutable completa de la revisión del modelo utilizada;
- número de paso, estado running/paused/completed/aborted;
- estado por neurona: potencial de membrana, umbral, tasa de fuga, duración del periodo refractario, fin del periodo refractario, último disparo y causas de pulsos aún acumuladas;
- estado por sinapsis: último paso de actualización y contador de activaciones exitosas;
- cola de pulsos pendientes: ID, RequestID, origen, origen/destino, intensidad, TTL y paso de creación;
- digest de contenido, enlace a la revisión anterior y CIDs de evidencia.

La copia del modelo dentro del checkpoint es intencional: una ejecución debe seguir siendo interpretable y recuperable aunque la entidad publique una revisión nueva de la topología. El digest confirma exactamente qué topología quedó fijada; no afirma que el algoritmo de ejecución sea correcto.

## Invariantes

- Debe existir una neurona dinámica para cada nodo y un estado para cada sinapsis, sin duplicados ni referencias desconocidas.
- Potenciales y parámetros deben ser finitos; umbral mayor que cero; fuga e intensidad dentro de [0,1].
- Los contadores y pasos no pueden apuntar al futuro respecto al paso confirmado.
- Cada pulso debe seguir una arista dirigida existente en la topología fijada, tener TTL entre 1 y 1024 y RequestID/origen no vacíos.
- La cola admite como máximo 4096 pulsos por checkpoint.
- El digest cubre el modelo fijado, el estado dinámico, la cola y la evidencia.
- Revisiones sucesivas incrementan exactamente en uno y enlazan el digest anterior. Los pasos no retroceden.
- Una ejecución completada o abortada es terminal.
- Una ejecución nueva debe fijar la revisión de modelo que está actualmente confirmada en la entidad.
- Las actualizaciones posteriores conservan la copia y el digest de modelo originales.

## Semántica efectiva del motor actual

`AdvanceComputationalExecution` sí implementa un paso determinista síncrono y puro sobre una ejecución validada. Calcula fuga exponencial del potencial, integra pulsos pendientes, descarta explícitamente los que llegan durante el periodo refractario, dispara neuronas al alcanzar el umbral, reinicia su potencial, fija el periodo refractario y propaga pulsos ponderados por las sinapsis salientes. Conserva las causas de los pulsos, reduce TTL y genera un nuevo checkpoint sellado con digest.

Esta semántica corresponde a una red de neuronas de integración y disparo (integrate-and-fire) simplificada. No es todavía un motor de perceptrones o de propagación hacia delante convencional.

**Importante:** `ComputationalActivation` (`identity`, `sigmoid`, `tanh`, `relu`) forma parte de la topología validada y fijada en el modelo, pero el motor `AdvanceComputationalExecution` actual no consulta ese campo para calcular la activación. En el paso actual, el disparo depende del potencial, umbral y periodo refractario; la intensidad propagada se limita al intervalo [0,1] y se multiplica por el peso sináptico. Por tanto, no se debe afirmar que las funciones sigmoid/tanh/ReLU están operativas en la inferencia hasta que exista implementación y pruebas específicas.

Los pulsos descartados por refractario también aparecen en `ConsumedPulseIDs` y se identifican por separado en `DroppedRefractoryPulseIDs`. No se mantienen en cola para reintento. Es una decisión semántica que los experimentos deben tener presente.

## Qué NO hace esta capa

El motor actual no actualiza pesos, no entrena modelos, no calcula gradientes, no implementa aprendizaje Hebbiano/supervisado, no selecciona ejecutores, no transmite inferencias por libp2p ni demuestra ejecución neuronal distribuida. El módulo tampoco convierte sus salidas en hechos: produce una transición candidata que solo adquiere estado persistente al pasar por la capability `model:execute` y `Entity.RequestTransition()`.

La evaluación de activaciones declaradas, aprendizaje, expiración/reintento alternativo de pulsos y ejecución distribuida requieren contratos, algoritmos y pruebas separados. Ningún resultado declarado como exitoso concede por sí mismo autoridad para cambiar el modelo.


La decisión de no mezclar activaciones feed-forward con la dinámica temporal integrate-and-fire se recoge en [NEURONAL_EXECUTION_SEMANTICS.md](NEURONAL_EXECUTION_SEMANTICS.md).

## Causas acumuladas

El estado de cada neurona conserva RequestID, OriginPeerID y TTL de las señales que contribuyeron al potencial todavía no disparado. Esto evita perder la procedencia cuando una neurona acumula potencial durante varios pasos. Las causas duplicadas por la misma solicitud y origen se consolidan conservando el TTL más restrictivo. El motor las consume al disparar y las propaga a las sinapsis salientes.

## Prueba de ciclo completo y recuperación

La prueba de integración `TestComputationalExecutionContinuesIdenticallyAfterPERRecovery` recorre el límite de persistencia real del adaptador Pebble:

1. confirma un modelo con `model:write`;
2. confirma una ejecución inicial con estímulo y `model:execute`;
3. calcula y confirma un checkpoint neuronal;
4. cierra el almacén, lo vuelve a abrir y reconstruye la entidad mediante `RecoverEntity`;
5. carga la ejecución desde el snapshot recuperado, avanza otro paso y confirma el checkpoint;
6. compara digest del checkpoint y del resultado con una ejecución de control que no se interrumpió.

El escenario comprueba continuidad de RootCID, versión/historial PER, digest y estado dinámico, y que la ejecución recuperada continúa de forma determinista. La prueba usa dos almacenes Pebble locales aislados; no prueba caída abrupta del proceso, pérdida eléctrica, corrupción física, recuperación entre máquinas ni ejecución neuronal distribuida.

Se ejecuta tres veces en la verificación de Go:
`go test ./runtime -run 'Test(ComputationalExecution|AdvanceComputationalExecution|ComputationalModel)' -count=3`.
