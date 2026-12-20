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
