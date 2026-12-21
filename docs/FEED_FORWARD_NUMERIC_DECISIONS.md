# Decisiones numéricas propuestas para feed-forward

Estado: propuesta técnica; no es todavía una capacidad del runtime.
Base: `main` tras el merge del contrato feed-forward.
Alcance: primera versión conservadora, sin alterar modelos v1 ni integrate-and-fire.

## 1. Evidencia del prototipo original

El código histórico contiene tres operaciones distintas:
- `sigmoid(x) = 1 / (1 + exp(-x))).
- `local-inference`: suma a una entrada `0.1 * weight` por cada sinapsis local y aplica sigmoid.
- La ruta distribuida local promedia las entradas y aplica sigmoid.

Los pesos se limitan a [0,1]. No hay una evaluación feed-forward completa por capas, ni sesgos, ni activación definida por nodo en ese algoritmo. El nuevo perfil formaliza una extensión; no debe describirse como una copia exacta del prototipo.

## 2. Decisiones propuestas para schema v2

| Elemento | Decisión inicial |
|---|---|
| Perfil | `feed_forward` explícito; v1 permanece sin reinterpretación |
| Pesos | Finito en [0,1], igual que el prototipo y v1 |
| Sesgos | No incluir en la primera v2; el original no los define |
| Entradas | Finita, asociada por ID a cada nodo input |
| Activación input | Solo identity; la entrada pasa sin transformación |
| Activación hidden/output | identity, sigmoid, tanh, ReLU |
| Topología | DAG obligatorio; ciclos rechazados |
| Aprendizaje | Fuera de esta fase; inferir no modifica pesos |
| Ejecución | Local y pura; no se simula distribución |

No introducir pesos negativos ni sesgos en esta primera versión. Si experimentos posteriores demuestran necesidad de inhibición o sesgo, se añadirá mediante otra versión explícita, con digest y pruebas propios.

## 3. Dominio y algoritmo numérico propuestos

- Entrada: finita y dentro de [-1,000,000, +1,000,000].
- Acumulación: IEEE-754 float64, orden canónico por ID de nodo origen y después ID de sinapsis; suma compensada (Neumaier).
- Rechazar suma ponderada o salida no finita, o con valor absoluto superior a 1,000,000,000,000. No saturar silenciosamente.
- Canonicalizar cada salida de nodo a 12 cifras significativas antes de utilizarla en la siguiente capa y antes de incluirla en el digest.
- Identificar el algoritmo en el resultado como `ieee754-f64-canonical-12-v1`.
- Cualquier cambio en orden de suma, redondeo, activaciones o límites exige nueva versión del algoritmo.

Activaciones:
- identity: `x`.
- ReLU: `max(0,x)`.
- sigmoid: rama estable para evitar overflow: si x>=0, `1/(1+exp(-x))`; si x<0, `exp(x)/(1+exp(x))`.
- tanh: `math.Tanh(x)`.

La garantía buscada no es igualdad bit a bit de operaciones internas entre todas las CPU: es igualdad exacta de las salidas canonicalizadas y del digest. Debe demostrarse con los mismos vectores en amd64 y arm64. Si algún vector diverge después de canonicalizar, no se habilita el perfil: se revisa el algoritmo o se adopta aritmética fija/entera. No se ajustan tolerancias después de ver resultados.

## 4. Límites iniciales de recursos (provisionales, sujetos a benchmark)

| Recurso | Techo inicial |
|---|---:|
| Nodos | 4,096 |
| Sinapsis | 65,536 |
| Entradas | 4,096 |
| Salidas | 4,096 |
| Grado entrante por nodo | 4,096 |
| Profundidad topológica | 256 |
| Operaciones (nodos + aristas) | 69,632 |

El validador debe comprobar límites antes de evaluar. El DAG se ordena topológicamente; nodos listos simultáneamente se desempatan por ID. Cada input debe participar en una ruta hacia una salida y cada hidden/output debe pertenecer a alguna ruta input→output. Rechazar nodos huérfanos.

Estos límites son hipótesis de partida, no resultados medidos. Medir tiempo, memoria asignada y tamaño del modelo en hardware modesto, amd64 y ARM64 antes de fijarlos definitivamente.

## 5. Reglas de canonicalización

1. Validar unicidad y normalizar IDs antes de construir el plan.
2. Ordenar entradas de cada nodo por ID del origen y luego ID de sinapsis.
3. Evaluar en orden topológico determinista; desempatar por ID estable.
4. No paralelizar el primer evaluador.
5. Canonicalizar cada salida de nodo antes de usarla en la siguiente capa.
6. El digest del resultado incluye digest del modelo, perfil, algoritmo numérico, digest de entradas canonicalizadas y salidas canonicalizadas.
7. Reordenar nodos, sinapsis o entradas en el JSON no puede cambiar el resultado canonicalizado ni el digest.

## 6. Validación adicional de v2

- Perfil reconocido y exactamente `feed_forward`.
- Al menos un input y un output.
- Activation identity en inputs.
- Sin aristas salientes de output ni entrantes a input.
- Sin ciclos, aristas duplicadas ni referencias inexistentes.
- Todos los nodos pertenecen a rutas input→output.
- Rechazar parámetros y grafos fuera de límites.

Estas reglas no se aplican retroactivamente a v1. No cambiar sus digests ni su comportamiento.

## 7. Pruebas antes de implementar

1. Vectores de referencia de las cuatro activaciones, incluidos extremos y valores no finitos.
2. Suma compensada con magnitudes muy diferentes y orden permutado.
3. Rechazo de entradas, sumas y salidas fuera de dominio.
4. DAG de varias capas, múltiples inputs y outputs.
5. Rechazo de ciclos, nodos huérfanos y rutas incompletas.
6. Rechazo de cada límite excedido.
7. Digest cambia ante cualquier cambio de modelo, activación, peso, entrada, perfil o algoritmo.
8. Igual resultado canonicalizado al permutar arrays de nodos, sinapsis y entradas.
9. Mismos vectores en amd64 y arm64: igualdad exacta de canonicalización y digest.
10. Benchmark de memoria y tiempo en tamaños pequeño, medio y máximo.
11. Persistir resultado por RequestTransition, recuperar y validar digest.
12. Tres ciclos completos, race detector y builds estáticos amd64/arm64.

## 8. Puerta de decisión

Esta propuesta permite diseñar schema v2 y sus pruebas de conformidad, pero no autoriza todavía el evaluador de producción. Antes de implementar:
- validar los límites en hardware modesto;
- demostrar digests idénticos amd64/arm64;
- congelar vectores de referencia sigmoid/tanh;
- comprobar que la semántica propuesta satisface los conceptos originales sin atribuirles capacidades que el prototipo no tenía.

Si falla una condición, corregir el contrato primero. El motor integrate-and-fire y v1 permanecen intactos.
