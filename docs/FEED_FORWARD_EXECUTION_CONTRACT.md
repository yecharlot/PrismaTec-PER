# Contrato propuesto para inferencia feed-forward en PER

Estado: diseño técnico; no implementado ni habilitado.
Base: ComputationalModel schema v1 y el motor integrate-and-fire existente.
Objetivo: recuperar la inferencia con activaciones del prototipo original sin reinterpretar modelos ni checkpoints ya persistidos.

## 1. Hechos que no deben cambiar

1. Los modelos v1 mantienen su esquema, digest, revisiones y significado histórico.
2. Un modelo v1 continúa asociado exclusivamente a la semántica temporal integrate-and-fire del motor actual.
3. `ComputationalNode.Activation` es actualmente metadato validado; no se ejecuta en `AdvanceComputationalExecution`.
4. `AdvanceComputationalExecution` conserva su contrato puro, síncrono, con potencial, fuga, umbral, refractario, pulsos, causas y TTL.
5. Ningún cálculo confirma estado por sí mismo. Toda persistencia continúa pasando por `Entity.RequestTransition`, autorización, capability, versión esperada, invariantes y evidencia.
6. ARKEA puede proponer y evaluar inferencias, pero no concede autoridad ni convierte una salida numérica en verdad.

## 2. Separación de perfiles

La siguiente versión del modelo debe declarar explícitamente un perfil de ejecución. No se infiere el perfil a partir de la activación de los nodos.

| Perfil | Esquema | Semántica |
|---|---|---|
| `integrate_and_fire` | v1 existente; perfil implícito por compatibilidad | Evolución temporal por pasos y propagación de pulsos. |
| `feed_forward` | nueva versión de esquema | Evaluación acíclica de una entrada finita, con activación por nodo y resultado sin estado temporal. |

Un modelo con perfil desconocido debe rechazarse. Nunca se debe aceptar un perfil y ejecutar otro como fallback.

La incorporación de un campo de perfil no debe modificar el JSON canónico ni los digests de modelos v1. La migración debe ser aditiva y versionada; no se debe rellenar retroactivamente un campo en objetos antiguos si eso cambia su digest.

## 3. Semántica propuesta de feed-forward

La inferencia debe ser una función pura:

`(model_revision, input_vector) -> inference_result`

- Cada valor de entrada se asocia por ID a un nodo de rol `input`; no se depende del orden de arrays o del JSON recibido.
- Se rechazan entradas ausentes, duplicadas, desconocidas, NaN o infinitas. La política para entradas adicionales debe ser estricta: rechazo, no ignorarlas.
- Los nodos de entrada son fuentes de valores; no reciben sinapsis entrantes.
- Los nodos ocultos y de salida se evalúan después de todas sus dependencias.
- Para cada nodo no-input, se calcula una suma ponderada de las salidas de sus predecesores y después se aplica la activación declarada en ese nodo.
- Un nodo no puede evaluarse hasta que todas sus entradas estén disponibles.
- El grafo debe ser un DAG. Los ciclos se rechazan; no se resuelven iterando ni se envían al motor temporal.
- El orden topológico debe ser canónico y determinista, con desempate por ID estable.
- El resultado contiene salida por nodo, salidas finales, revisión y digest del modelo, digest de entradas, versión del algoritmo numérico y digest del resultado.
- La inferencia no modifica pesos, topología, checkpoints integrate-and-fire ni estado de ejecución.

## 4. Decisiones que requieren cierre antes de implementar

No deben resolverse implícitamente durante la programación:

### 4.1 Aritmética reproducible

El contrato debe definir si el resultado debe ser idéntico entre arquitecturas y versiones de runtime. Usar directamente `float64` y funciones de biblioteca como `sigmoid`/`tanh` puede no garantizar igualdad bit a bit entre plataformas.

Opciones a evaluar:
- aritmética IEEE-754 con alcance de reproducibilidad limitado y explícito;
- punto fijo con escala, redondeo, saturación y operaciones enteras especificadas;
- funciones de activación deterministas versionadas (por ejemplo, tablas o aproximaciones con dominio y error máximo definidos).

La elección debe medirse en amd64 y arm64. No se debe declarar determinismo distribuido hasta demostrar igualdad del resultado y digest entre ambas arquitecturas.

### 4.2 Pesos y sesgos

El esquema v1 valida pesos en [0,1]. No ampliar silenciosamente ese rango ni introducir sesgos en v1.

Para v2 hay que decidir y versionar:
- si los pesos pueden ser negativos y su rango exacto;
- si existe sesgo por nodo, su rango y su inclusión en el digest;
- si se mantienen límites distintos para nodos input, hidden y output.

La primera implementación debe preferir el contrato mínimo que pueda probarse. Si se mantiene [0,1] y sin sesgos, documentar esa limitación funcional; si se amplía, hacerlo solo en v2.

### 4.3 Activaciones

Definir fórmulas, dominios, tratamiento de extremos y resultados numéricos de:
- identity;
- sigmoid;
- tanh;
- ReLU.

Debe quedar explícito si los nodos input pasan valores sin transformar (propuesta recomendada) y si la activación se aplica solo a hidden/output. Los casos de referencia deben fijarse antes de implementar.

### 4.4 Límites de recursos

Definir límites versionados de nodos, sinapsis, entradas, profundidad, operaciones y tamaño de resultado. El algoritmo debe rechazar modelos que excedan límites antes de consumir recursos desproporcionados. No se debe usar concurrencia no determinista para acelerar la evaluación inicial.

## 5. Resultado y autoridad PER

El resultado debe ser un objeto inmutable separado de `ComputationalExecution`. Debe incluir al menos:

- ID de inferencia y referencia a la revisión/digest del modelo;
- valores de entrada canonicalizados o digest de entradas más CID de evidencia;
- salidas por nodo y salidas finales;
- perfil, versión de algoritmo y versión numérica;
- digest del resultado;
- evidencia de origen y parámetros no secretos necesarios para reproducirlo.

El cálculo es local y puro. Si el resultado debe formar parte del historial de la entidad, se presentará como propuesta tipada y se confirmará por `RequestTransition` con una capability específica o una capability `model:execute` cuya semántica quede documentada. Una ejecución rechazada no puede dejar resultado parcial en el estado confirmado.

La persistencia de resultados no debe duplicar innecesariamente todos los datos de entrada si existe un CID verificable; pero tampoco debe confundir un CID referenciado con disponibilidad, autenticidad o veracidad de su contenido.

## 6. Compatibilidad con ARKEA y LispAI

- ARKEA puede elegir una revisión de modelo, preparar entradas, solicitar la evaluación y comparar resultados.
- LispAI puede construir propuestas tipadas, pero no saltarse las capacidades ni escribir directamente en el estado PER.
- La inferencia feed-forward no puede cambiar pesos. El aprendizaje, si se incorpora, será otro contrato que genere una nueva revisión inmutable del modelo con algoritmo, datos, parámetros y evidencia reproducibles.
- La salida de una inferencia es un resultado computacional, no una creencia validada ni una autoridad de transición.
- La ejecución distribuida y la selección/verificación de ejecutores quedan fuera de la primera implementación local. No se debe simular distribución publicando una solicitud en libp2p sin acreditar quién la ejecutó y qué resultado se verificó.

## 7. Matriz mínima de pruebas

### Validación de modelo
1. Rechazar ciclos, referencias colgantes, direcciones inválidas y roles incompatibles.
2. Rechazar IDs duplicados, valores no finitos y parámetros fuera de rango.
3. Rechazar perfil o versión de esquema no soportados.
4. Comprobar que cambiar perfil, activación, peso, sesgo o límites altera el digest.
5. Confirmar que modelos v1 conservan byte por byte su JSON canónico y digest histórico.

### Evaluación matemática
6. Casos de referencia para cada activación, incluidos cero, valores negativos/positivos y extremos.
7. Rechazo de entradas ausentes, extra, duplicadas y no finitas.
8. Permutar nodos y sinapsis en el documento de entrada y obtener el mismo resultado y digest.
9. DAGs de varios niveles y múltiples predecesores con resultados conocidos.
10. Rechazo de ciclos y de grafos desconectados si el contrato final los prohíbe.
11. Límites de tamaño, profundidad y operaciones sin overflow ni consumo no acotado.

### Portabilidad y persistencia
12. Ejecutar los mismos vectores en amd64 y arm64 y comparar resultados y digests conforme a la garantía numérica elegida.
13. Repetir tres ciclos completos de verificación.
14. Confirmar resultado por transición PER, cerrar el almacén, recuperar la entidad y verificar digest, historial y continuidad.
15. Rechazar capability ausente, versión esperada obsoleta y propuesta alterada sin mutar estado ni historial.
16. Comparar el resultado recuperado con una ejecución de control no interrumpida.

## 8. Secuencia de implementación

1. Cerrar las decisiones numéricas, de pesos/sesgos, activaciones y límites.
2. Definir el esquema v2 y sus reglas de canonicalización/digest sin tocar v1.
3. Implementar validador de DAG y pruebas de canonicalización.
4. Implementar el evaluador puro y vectores de referencia.
5. Añadir resultado inmutable y propuesta PER autorizada.
6. Integrar la recuperación del resultado y la proyección ARKEA.
7. Ejecutar tres ciclos de pruebas, race detector y builds amd64/arm64.
8. Fusionar a `main` solo después de pasar las verificaciones; no habilitar ejecución distribuida ni aprendizaje en esta fase.

## 9. Criterio de aceptación

La fase no está terminada porque el código compile. Se acepta únicamente cuando:
- v1 conserva sus digests y comportamiento;
- v2 rechaza perfiles y topologías no válidos;
- feed-forward produce resultados reproducibles bajo la garantía numérica declarada;
- la persistencia sigue el único camino de transición PER;
- una entidad recuperada reproduce el mismo resultado;
- ARKEA/LispAI no adquieren autoridad implícita;
- todas las pruebas anteriores pasan en tres ciclos y en los builds soportados.

Hasta entonces, `feed_forward` es una especificación propuesta, no una capacidad disponible.

La propuesta numérica y de límites iniciales para schema v2 está en [FEED_FORWARD_NUMERIC_DECISIONS.md](FEED_FORWARD_NUMERIC_DECISIONS.md). Sus valores siguen pendientes de validación cruzada amd64/arm64 y benchmark; no autorizan todavía la implementación de producción.
