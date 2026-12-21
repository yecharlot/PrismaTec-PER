# Motor determinista de pasos neuronales

## Alcance

AdvanceComputationalExecution calcula exactamente un paso síncrono de una ejecución validada. Es una función pura: no abre red, no selecciona nodos remotos, no escribe estado PER y no modifica los pesos. Devuelve un nuevo checkpoint sellado y un resultado reproducible. El consumidor debe presentar ese checkpoint mediante ComputationalExecutionProposal y Entity.RequestTransition con model:execute.

## Reglas de un paso

1. Incrementar el número de paso una unidad.
2. Aplicar fuga discreta a cada neurona: potencial = potencial anterior × exp(-leak_rate).
3. Procesar la cola de pulsos pendiente. Un pulso dirigido se integra en su neurona destino, salvo que esta continúe en periodo refractario; en ese caso se consume y queda registrado como descartado.
4. Acumular RequestID, OriginPeerID y TTL en el estado de la neurona. Las causas sobreviven entre pasos y se canonicalizan por solicitud/origen; si llegan duplicados, se conserva el TTL más restrictivo.
5. Una neurona elegible dispara cuando potencial >= umbral. El disparo reinicia el potencial a cero, actualiza LastSpikeStep y fija RefractoryUntilStep = paso_de_disparo + refractory_period_steps + 1. Los pulsos entrantes durante el periodo refractario no se integran.
6. Cada sinapsis saliente de una neurona que dispara genera una señal para cada causa con TTL > 1. Intensidad total de salida = min(potencial al disparar, 1) × peso sináptico. Si hay varias causas propagables, la intensidad se reparte entre ellas. Cada salto sináptico reduce TTL en uno.
7. Actualizar contadores sinápticos y sellar el nuevo checkpoint con revisión incrementada, digest anterior y digest de contenido.

El motor no convierte un firing sin causa en una solicitud nueva: lo informa en UnattributedFiringNodeIDs y no genera pulsos de salida para ese firing. Las señales emitidas conservan RequestID y origen del conjunto causal.

## Determinismo y límites

- La topología y los pesos proceden de la copia de modelo fijada en el checkpoint.
- Las listas de pulsos, causas, nodos disparados y resultados se ordenan canónicamente.
- Los IDs de pulsos emitidos derivan del ID de ejecución, digest del checkpoint padre, paso, sinapsis, RequestID y origen; ramas divergentes no reutilizan la misma identidad de pulso.
- La fuga es por paso, no por reloj de pared; no se utiliza time.Now ni latencia de red.
- TTL limita saltos por la topología neuronal; la distribución entre procesos/nodos y su coste de transporte siguen siendo responsabilidad de una capa posterior.
- Se rechazan desbordamientos de paso, revisión, potencial, refractario y contadores.
- El resultado contiene el digest del checkpoint siguiente y su propio digest.

La evolución compatible de perfiles neuronales y activaciones está definida como propuesta en [NEURONAL_EXECUTION_SEMANTICS.md](NEURONAL_EXECUTION_SEMANTICS.md).

## Límites deliberados

Este es un motor local y síncrono de referencia. No demuestra inferencia útil, aprendizaje Hebbiano, aprendizaje supervisado, consenso entre ejecutores ni ejecución neuronal distribuida. Los resultados son reproducibles dentro de esta semántica definida; su calidad estadística debe evaluarse con experimentos separados. Los cambios de peso continúan siendo nuevas revisiones ComputationalModel autorizadas por PER.
