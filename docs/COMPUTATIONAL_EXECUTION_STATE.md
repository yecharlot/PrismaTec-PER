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

## Qué NO hace esta capa

Este contrato no dispara neuronas, no consume pulsos, no calcula inferencias, no programa ejecutores, no transmite mensajes libp2p, no actualiza pesos y no entrena modelos. Solo permite representar y persistir checkpoints completos, verificables y recuperables mediante PER.

Los siguientes módulos deben definir, por separado, la semántica determinista del paso neuronal, consumo/expiración de pulsos, evidencia de inferencia, selección y autorización de ejecutores, y propuestas de aprendizaje. Ningún resultado declarado como exitoso concede por sí mismo autoridad para cambiar el modelo.


## Causas acumuladas

El estado de cada neurona conserva RequestID, OriginPeerID y TTL de las señales que contribuyeron al potencial todavía no disparado. Esto evita perder la procedencia cuando una neurona acumula potencial durante varios pasos. Las causas duplicadas por la misma solicitud y origen se consolidan conservando el TTL más restrictivo. El motor las consume al disparar y las propaga a las sinapsis salientes.
