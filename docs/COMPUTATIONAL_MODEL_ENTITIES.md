# Modelos computacionales como entidades PER

## Alcance de la primera integración

Los modelos de redes neuronales distribuidas del diseño original se representan como estado de dominio versionado dentro de una entidad PER. No se crea una identidad paralela: RootCID, autoridad, persistencia, recuperación y versión de la entidad siguen perteneciendo a PER.

Esta primera capa incorpora:

- Topología explícita de nodos de entrada, ocultos y salida.
- Activaciones tipadas y sinapsis dirigidas.
- Pesos finitos acotados entre 0 y 1, conforme al rango definido en el manual original.
- Digest SHA-256 canónico del contenido y enlace al digest de la revisión anterior.
- Evidencias CID referenciadas sin confundir referencia con validación/autenticación de la evidencia.
- Propuesta de mutación tipada que solo modifica el borrador aislado de `MutableState`.

## Camino de escritura

El consumidor crea y sella un `ComputationalModel`, lo envuelve en `ComputationalModelProposal` y lo envía a `Entity.RequestTransition` con la capability `model:write` y la versión esperada de la entidad. La operación comprueba que la primera revisión sea 1 y que las siguientes incrementen la revisión y enlacen el digest anterior. PER autentica, autoriza, valida la versión de la entidad, aplica invariantes, genera evidencia y persiste registro + outbox atómicamente.

Una propuesta rechazada no cambia memoria ni versión. La revisión interna del modelo y la versión de la entidad son contadores distintos.

## Lo que todavía no afirma

Este módulo no implementa ejecución neuronal, entrenamiento Hebbiano/supervisado, inferencia local/distribuida, selección de ejecutores, aprendizaje federado ni validación estadística. Tampoco demuestra que un CID referenciado esté disponible o que su contenido sea confiable. Esas capacidades requieren contratos de ejecución y registros de resultados reproducibles, que deberán integrarse por propuestas PER y evaluación ARKEA, nunca por escritura directa.

ARKEA puede descomponer tareas, descubrir composiciones y evaluar hipótesis sobre modelos y resultados; no adquiere autoridad para cambiar pesos. LispAI podrá construir propuestas tipadas, pero la capability y el commit continúan bajo PER.


## Proyección en el grafo intelectual ARKEA

PERIntellectualGraph.ImportComputationalModels proyecta los modelos confirmados en el estado de la misma entidad PER como objetos computational-model del grafo intelectual:

- La identidad propietaria sigue siendo el RootCID de la entidad PER; el grafo no crea otra identidad ni otra autoridad.
- El payload conserva el modelo validado, el RootCID de origen y la versión PER observada al importarlo.
- El ID lógico del objeto es estable (computational-model:<id>). La versión del objeto del grafo es una secuencia local de proyección; no se confunde con ComputationalModel.Revision ni con la versión PER.
- Los CIDs de evidencia del modelo se conservan como referencias. Su presencia no demuestra autenticidad, disponibilidad ni verdad.
- La importación es incremental e idempotente por digest del modelo. Los cambios producen nuevas versiones inmutables; nunca sobrescriben la anterior.
- La cabeza del grafo solo se hace visible mediante la transición PER autorizada que ya utiliza PERIntellectualGraph.Commit.

Esta integración permite que ARKEA relacione topología, sinapsis, revisiones y evidencia con hipótesis, observaciones y motores intelectuales. Todavía no ejecuta la red neuronal: entrenamiento, inferencia, aprendizaje Hebbiano/supervisado y distribución entre nodos siguen siendo etapas posteriores con contratos y evidencias reproducibles.


## Diferencia respecto al modelo neuronal dinámico del código original

El código histórico contiene un segundo nivel que todavía no está representado por ComputationalModel:

- Estado dinámico de neurona: potencial de membrana, umbral de disparo, tasa de fuga, periodo refractario y último disparo.
- Estado de sinapsis: peso, último cambio y contador de activaciones exitosas.
- Propagación de pulsos entre nodos, con destino y señal de intensidad.
- Solicitudes de inferencia con RequestID, origen y TTL.
- Consultas de memoria distribuida con identidad de consulta, origen y TTL.
- Actualización Hebbiana que refuerza o debilita pesos según el resultado declarado.

La topología versionada incorporada en PER cubre nodos, roles, activaciones, conexiones y pesos iniciales/evolutivos. El estado temporal de neuronas, el ciclo de disparo y el periodo refractario pertenecen a checkpoints de ejecución separados. Ya existe un evaluador feed-forward local de solo lectura; no es inferencia distribuida ni un protocolo de aprendizaje.

Esta separación es deliberada: la topología del modelo es definición persistente; el potencial de membrana y los contadores de disparos son estado de ejecución. La siguiente especificación debe decidir si ese estado dinámico pertenece a una entidad neuronal por nodo o a una sesión/ejecución versionada del modelo. No se debe mezclar silenciosamente con la definición estática.

El código histórico también tiene límites que no deben copiarse como garantías: la selección de vecino elige el mayor peso, pero el reenvío publica por el topic general y no usa realmente el destino; el cálculo histórico local promediaba entradas y aplicaba sigmoid; y el aprendizaje usaba un booleano de éxito declarado. Son prototipos útiles para recuperar conceptos (spikes, TTL, refuerzo, memoria distribuida), no algoritmos validados de inferencia o aprendizaje distribuido.

Por tanto, el próximo módulo neuronal deberá separar:
1. definición/topología inmutable del modelo;
2. estado dinámico de cada ejecución o neurona;
3. solicitud de inferencia y plan de distribución;
4. resultado y métricas reproducibles;
5. propuesta de aprendizaje con datos, algoritmo, parámetros y evidencia;
6. transición PER que autoriza y persiste el nuevo estado.

ARKEA podrá descubrir composiciones, planificar consultas y evaluar resultados; no debe convertir por sí solo un resultado de inferencia en verdad ni un éxito declarado en permiso para modificar pesos.


La distinción entre dinámica integrate-and-fire y futura inferencia feed-forward, así como la semántica pendiente de las activaciones, está documentada en [NEURONAL_EXECUTION_SEMANTICS.md](NEURONAL_EXECUTION_SEMANTICS.md).

## Estado dinámico separado

El contrato de checkpoint de ejecución está en [COMPUTATIONAL_EXECUTION_STATE.md](COMPUTATIONAL_EXECUTION_STATE.md). ComputationalExecution conserva potenciales, umbrales, fuga, refractario, contadores sinápticos y pulsos pendientes sin modificar la topología. Cada ejecución fija una copia y digest de su revisión de modelo, de modo que sigue siendo recuperable cuando la entidad publique una topología posterior. La capability model:execute autoriza propuestas de checkpoint; el módulo aún no ejecuta inferencia ni aprendizaje.


## Ejecución determinista local

El primer motor síncrono de referencia está especificado en [DETERMINISTIC_NEURON_STEP_ENGINE.md](DETERMINISTIC_NEURON_STEP_ENGINE.md). Avanza un paso de forma pura, aplica fuga discreta y periodo refractario, conserva las causas de pulsos entre pasos y calcula pulsos salientes ponderados. Devuelve un checkpoint sellado, pero no lo confirma: la transición PER con model:execute sigue siendo obligatoria. No es un ejecutor distribuido ni un algoritmo de aprendizaje.

La propuesta de decisiones numéricas y límites para una futura inferencia feed-forward v2 está en [FEED_FORWARD_NUMERIC_DECISIONS.md](FEED_FORWARD_NUMERIC_DECISIONS.md); no modifica el contrato actual de modelos v1.


## Evaluación feed-forward local

`EvaluateComputationalModel` ejecuta de forma pura una topología dirigida acíclica (DAG). Requiere exactamente un valor finito por cada nodo de entrada, ordena los nodos topológicamente de forma determinista, calcula la suma ponderada de entradas y aplica la activación declarada por cada nodo. Rechaza ciclos, entradas ausentes o adicionales y resultados no finitos.

El resultado contiene salidas, traza por nodo (entrada ponderada y activación), revisión/digest del modelo y un digest reproducible de la evaluación. La API local del nodo es `POST /api/v1/computational-models/evaluate`; el panel incluye un banco de pruebas de entradas y salidas.

Esta evaluación es de solo lectura: no cambia pesos, no entrena, no persiste el resultado y no distribuye la ejecución entre peers. Es distinta del motor temporal integrate-and-fire descrito en `DETERMINISTIC_NEURON_STEP_ENGINE.md`. El aprendizaje y la inferencia distribuida siguen pendientes.
