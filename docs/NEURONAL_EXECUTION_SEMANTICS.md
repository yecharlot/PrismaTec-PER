# Decisión de semántica neuronal: estado actual y evolución compatible

Fecha: 21 de diciembre de 2026

## Decisión de esta revisión

No aplicar `sigmoid`, `tanh` o `relu` dentro de `AdvanceComputationalExecution` como un cambio local. El motor actual tiene una semántica de integración y disparo (integrate-and-fire): acumula potencial, aplica fuga, compara con umbral, respeta refractario y propaga pulsos. Insertar una función de activación convencional en ese ciclo sin definir su punto de aplicación alteraría la dinámica existente y produciría una mezcla no especificada de dos modelos de cómputo.

Se conserva el comportamiento actual sin cambios. Las activaciones declaradas en `ComputationalNode` se reconocen como metadatos tipados del esquema actual, no como funciones ejecutadas por el motor. Esta limitación debe permanecer visible en APIs, panel y documentación.

## Evidencia del código actual

### Runtime PER

- `ComputationalModel` valida `identity`, `sigmoid`, `tanh` y `relu`, y los incorpora al digest canónico del modelo.
- `ComputationalExecution` fija la revisión y el digest del modelo y conserva potencial, umbral, fuga, refractario, causas, pulsos y contadores de sinapsis.
- `AdvanceComputationalExecution` no lee `ComputationalNode.Activation`.
- La intensidad de disparo actual se limita a [0,1] a partir del potencial de membrana. La intensidad transmitida se multiplica por el peso sináptico y se reparte entre causas propagables.
- La transición que persiste cada checkpoint sigue pasando por `RequestTransition` y la capability `model:execute`.

### Código histórico original

El nodo original contiene dos ideas relacionadas, pero no un algoritmo neuronal completo y coherente:

1. Un estado dinámico de neurona con potencial de membrana, umbral, fuga, periodo refractario y sinapsis; el disparo propaga un spike.
2. Una operación `sigmoid` y una inferencia local que promedia entradas y añade una contribución simple de pesos antes de aplicar sigmoid.

La segunda operación no es una capa feed-forward completa: no define activaciones por nodo, sesgos, orden topológico de evaluación, múltiples capas, normalización de entradas ni una regla de aprendizaje reproducible. El reenvío distribuido histórico tampoco acredita que el nodo destino seleccionado sea el que ejecuta el trabajo. Estos elementos son origen conceptual, no garantías que deban copiarse literalmente.

## Propuesta para la siguiente versión del contrato

Mantener dos semánticas explícitas, sin mezclarlas:

| Perfil | Propósito | Regla de ejecución |
|---|---|---|
| `integrate_and_fire` | Dinámica temporal, potencial, spikes, fuga, refractario y TTL | Conserva el motor síncrono actual; activación convencional no altera el disparo |
| `feed_forward` | Inferencia acíclica por capas con activaciones matemáticas | Evalúa entradas, suma ponderada (y sesgo explícito si se incorpora), aplica activación por nodo y produce salidas |

No añadir el perfil hasta definir y probar su contrato. En particular:

- El perfil debe formar parte de la revisión inmutable del modelo y, por tanto, de su digest.
- Debe definirse si los nodos de entrada aplican activación o pasan valores sin transformar.
- Deben definirse sesgos, rangos de entrada/salida y tratamiento de valores no finitos.
- El grafo debe ser acíclico para feed-forward; ciclos pertenecen a otro motor con semántica temporal.
- Debe definirse un orden de evaluación determinista independiente del orden JSON de nodos/sinapsis.
- Deben fijarse casos de referencia numéricos para cada activación y pruebas de extremos/overflow.
- La ejecución debe devolver entradas efectivas, salidas por nodo, digest del resultado y referencias de procedencia; la persistencia del checkpoint continúa siendo una transición PER.
- La selección de ejecutores, autorización de datos, transporte y verificación distribuida quedan fuera del cálculo matemático puro.

## Pruebas mínimas antes de habilitar feed-forward

1. Identidad: salida igual a la suma ponderada según la definición formal elegida.
2. Sigmoid: valores de referencia para 0 y extremos positivos/negativos, evitando overflow.
3. Tanh: simetría impar, valor 0 y saturación numérica.
4. ReLU: negativos, cero y positivos.
5. Topología: rechazar ciclos y referencias inválidas.
6. Determinismo: permutar orden de nodos/sinapsis y obtener el mismo digest y resultado.
7. Integridad: modificar activación, peso, sesgo o perfil invalida el digest.
8. Persistencia: confirmar resultado/checkpoint por `RequestTransition`, cerrar, recuperar y reproducir la continuación.
9. Aislamiento: rechazos por capability o versión esperada no modifican modelo, ejecución ni historia.
10. Tres ciclos completos de verificación, incluyendo race detector y pruebas de recuperación.

## Compatibilidad y migración

No reescribir modelos v1 ni cambiar sus digests. Una futura semántica ejecutable debe introducir una nueva versión de esquema o un contrato explícito compatible, con migración aditiva. El motor debe rechazar perfiles que no implemente; nunca debe aceptar silenciosamente un perfil y ejecutar otro.

Los modelos ya almacenados conservan su identidad, digest, revisión y significado histórico. La incorporación de un perfil feed-forward será una nueva revisión o esquema, no una reinterpretación retroactiva.

## Conclusión

El motor integrate-and-fire actual tiene una ruta reproducible y recuperable en PER. La inferencia feed-forward inspirada en el prototipo original es una capacidad distinta y aún no implementada. Separarlas preserva lo que ya funciona y permite recuperar la idea de activaciones sin falsear el estado actual ni degradar la dinámica neuronal existente.

La propuesta de dominio numérico, activaciones estables, canonicalización y límites para el futuro perfil feed-forward está en [FEED_FORWARD_NUMERIC_DECISIONS.md](FEED_FORWARD_NUMERIC_DECISIONS.md). Sigue siendo una propuesta hasta superar pruebas de portabilidad y benchmarks.
