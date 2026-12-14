# ARKEA — Fundamento de la arquitectura intelectual recursiva

**Estado:** investigación y contrato inicial 0.1  
**Ubicación:** subsistema nativo de PrismaTec-PER  
**Implementación:** Go; consume los mecanismos públicos de `runtime`.

## Propósito

ARKEA investiga una arquitectura en la que una abstracción puede reconocer relaciones, razonar, generar nuevas abstracciones, validar sus creaciones y evolucionar sus propios mecanismos intelectuales. No se afirma todavía que produzca inteligencia emergente: esa afirmación requiere experimentos reproducibles.

ARKEA nace dentro del modelo de existencia de PER. No implementa una segunda identidad, almacén, custodia, recuperación ni ruta de mutación. Cada abstracción que deba persistir como entidad debe utilizar los mecanismos de identidad y evolución de PER.

## Principios fundacionales

1. **Independencia intelectual:** una abstracción intelectual requiere identidad propia, autonomía operacional e intelectual y generatividad recursiva. Procedencia no equivale a dependencia.
2. **Validación constitutiva:** crear no basta. Toda creación debe poder evaluarse y el mecanismo evaluador debe exponer sus criterios y límites.
3. **Permanencia dimensional:** toda validación conserva tres dimensiones: interna, relacional y externa. Sus criterios, evidencias, interpretaciones y relaciones pueden evolucionar.
4. **Resolución recursiva:** ante incompatibilidades se intenta compatibilizar, contextualizar y, si la estructura es insuficiente, reorganizar o generar una abstracción nueva.
5. **Generación dual:** una abstracción puede generarse por necesidad (insuficiencia detectada) o por descubrimiento (posibilidad nueva).
6. **Continuidad legítima:** identidad, procedencia y evolución deben respetar RootCID, autoridad, transiciones y recuperación de PER.

## Integración nativa con PER

ARKEA importa y reutiliza:
- `runtime.Entity` y `runtime.Identity` para identidad y vinculación de una abstracción con una entidad persistente.
- `runtime.Snapshot` para referenciar una versión observada, sin duplicar la memoria confirmada.
- `runtime.RootCID` como identidad conceptual estable.
- `runtime.ZyrionValue` para resultados ternarios explícitos.
- Los contratos existentes de creencias, evidencia, registros cognitivos, Gene y `RequestTransition()` cuando el flujo requiera persistencia o mutación.

ARKEA no puede autenticar actores, conceder capacidades, ejecutar Gene, escribir directamente en una entidad ni confirmar transiciones. Una propuesta intelectual no es autoridad. Toda mutación confirmada continúa pasando por `Entity.RequestTransition()`.

El Mind existente en `runtime.EvaluateMind` se conserva como coordinador cognitivo implementado. ARKEA amplía el campo de investigación; no lo reemplaza ni atribuye a ese coordinador capacidades aún no implementadas.

## Modelo semántico inicial

Una abstracción ARKEA es un descriptor intelectual vinculado a una entidad PER:

`A = (RootCID, EntityVersion, Label, Relations, Capabilities, Constraints, Provenance)`

- `RootCID`: identidad persistente de la entidad PER.
- `EntityVersion`: versión concreta cuyo estado fue observado.
- `Relations`: relaciones semánticas que la abstracción declara.
- `Capabilities`: capacidades descriptivas disponibles; no son permisos.
- `Constraints`: condiciones y límites declarados.
- `Provenance`: relación explícita con abstracciones o entidades de origen.

El descriptor no copia el estado privado de PER ni pretende revelar la implementación de los mecanismos que describe. Su validez depende de la entidad y versión a las que está vinculado.

## Validación Unificada (MVU)

Las tres dimensiones son obligatorias y no se someten a votación:

- **Interna:** coherencia de la abstracción con su estructura, identidad, reglas y restricciones.
- **Relacional:** compatibilidad con las abstracciones y relaciones pertinentes.
- **Externa:** correspondencia con evidencia y condiciones del entorno referido.

Cada evaluación debe declarar contexto, resultado Zyrion, justificación y referencias de evidencia. La ausencia de evidencia se conserva como indeterminación, no se transforma en falsedad ni en verdad.

El primer unificador es conservador:
- Las tres dimensiones verdaderas → aceptación dentro del alcance declarado.
- Alguna dimensión indeterminada y ninguna contradicha → solicitar evidencia o evaluación adicional.
- Una dimensión contradicha → revisión; la naturaleza del fallo distingue corrección, reorganización o generación de una abstracción nueva.

Una dimensión no puede ser omitida por conveniencia contextual. El contexto determina cómo se interpreta y qué evidencia es pertinente, no elimina la dimensión.

## Límites de la primera versión

Esta fundación no implementa todavía:
- un motor general de silogismo o un sistema completo de pruebas;
- descubrimiento autónomo de evidencia;
- generación autónoma de abstracciones hijas con identidad PER propia;
- aprendizaje o modificación autónoma de reglas;
- validación externa universal;
- demostración de inteligencia emergente.

Esos mecanismos se incorporarán en etapas pequeñas y con pruebas falsables. No se confundirá una combinación de datos o reglas preprogramadas con una capacidad intelectual nueva.

## English summary

ARKEA is a native recursive abstract-intelligence research architecture inside PrismaTec-PER. It reuses PER identity, snapshots, Zyrion's explicit ternary values, evidence, cognitive records, and the sole authorized transition path. Its foundational hypothesis is that an abstraction can reason over relations, generate new abstractions, validate creations through permanent internal/relational/external dimensions, and recursively evolve its intellectual mechanisms. This is a research contract, not a claim that emergent intelligence has already been demonstrated.


## Motor de razonamiento relacional 0.1

`arkea.Reason` implementa el primer motor declarativo de silogismo relacional:

- Una afirmación es una terna tipada `(subject, predicate, object)`, acompañada por un valor Zyrion y referencias de evidencia.
- Una regla contiene una o más premisas y una conclusión; las variables se expresan como términos `$variable`.
- El motor unifica variables, combina premisas mediante la conjunción ternaria de Zyrion y deriva nuevas afirmaciones.
- Las conclusiones conservan RootCID, versión observada, regla, premisas y evidencia de origen.
- La clausura recursiva se detiene al alcanzar un punto fijo o un límite explícito de rondas, derivaciones o evaluaciones.
- Los hechos falsos se conservan como información, pero no se utilizan como soporte positivo de una conclusión.
- Los hechos indeterminados producen conclusiones indeterminadas; nunca se convierten silenciosamente en verdaderos.
- Si una misma relación tiene soporte verdadero y falso, el motor la trata como indeterminada para inferir y expone la contradicción en el resultado.

El punto de entrada `ReasonForAbstraction` comprueba que la abstracción siga vinculada a la identidad y versión actuales de la entidad PER antes de iniciar el razonamiento. Una evolución posterior vuelve obsoleta esa descripción y exige reconstruir o actualizar su vínculo explícitamente.

Este motor es deliberadamente acotado: ejecuta reglas relacionales declarativas, no interpreta lenguaje natural, no descubre por sí solo reglas nuevas y no prueba todavía la generación de abstracciones. Tampoco resuelve automáticamente contradicciones entre afirmaciones incompatibles. Es una primera base falsable para ampliar después el silogismo propio de cada abstracción.


## Generador de candidatas de abstracción 0.1

`arkea.GenerateCandidate` introduce una primera generación estructurada y deliberadamente acotada:

1. Recibe una necesidad intelectual tipada: problema observado, resultado requerido, identificador de capacidad, contexto y referencias de evidencia.
2. Exige que la estructura actual haya sido evaluada en las tres dimensiones y que el unificador haya identificado una insuficiencia estructural. Una contradicción corregible o una mera indeterminación no autorizan esta etapa.
3. Exige al menos dos capacidades subyacentes declaradas en abstracciones fuente válidas y versionadas. No inspecciona ni presupone sus implementaciones.
4. Construye un descriptor candidato que compone las capacidades declaradas, conserva restricciones y registra la procedencia de las fuentes.
5. Somete la candidata a una segunda validación independiente: interna, relacional y externa. Cada dimensión debe aportar evidencia referenciada.
6. Solo marca la candidata como elegible cuando las tres dimensiones la aceptan. La indeterminación se conserva y no equivale a aprobación.

El identificador `CandidateID` es una huella SHA-256 del contenido provisional. No es un RootCID, no crea una entidad PER, no confiere autoridad ni confirma una transición. La candidata permanece como propuesta hasta que un flujo PER autorizado decida si debe convertirse en una entidad persistente.

### Límite científico de esta etapa

Este generador no descubre por sí solo necesidades, no inventa capacidades a partir de lenguaje natural y no evalúa autónomamente la evidencia. La necesidad, las fuentes, la composición propuesta y las evaluaciones se entregan como entradas estructuradas. Por tanto, demuestra composición verificable y controlada de capacidades declaradas, no todavía la emergencia de una capacidad intelectual genuinamente nueva.

La siguiente prueba debe comparar la capacidad de la estructura original con la candidata sobre una tarea previamente no resoluble, utilizando criterios y datos independientes, y comprobar que el resultado no sea una mera repetición de una regla preprogramada.


## Protocolo experimental de capacidad nueva 0.1

`arkea.EvaluateExperiment` establece un protocolo de comparación pareada para una candidata elegible:

1. El plan identifica la candidata, la capacidad propuesta, las capacidades del sistema base y los conjuntos de desarrollo y evaluación.
2. Exige al menos tres tareas reservadas (`holdout`) y prohíbe que una tarea de desarrollo aparezca también en evaluación.
3. Para cada tarea reservada se registra una observación del sistema base y otra de la candidata, con el mismo identificador de tarea, huella de entrada idéntica, perfil de presupuesto idéntico, resultado Zyrion, huella de salida, capacidades utilizadas y referencias de evidencia.
4. La observación base debe limitarse a las capacidades declaradas. La observación candidata debe registrar la capacidad propuesta y todas las capacidades fuente declaradas.
5. Se requieren dos revisiones de novedad declaradas independientes, con justificación y evidencia. La independencia es una declaración registrada, no una identidad autenticada criptográficamente en esta versión.
6. Si el sistema base resuelve una tarea, la candidata no demuestra una nueva capacidad respecto a ese caso. Si la candidata falla, la afirmación se rechaza. Si hay indeterminación o faltan revisiones positivas, el resultado queda inconcluso.
7. Solo se informa apoyo experimental acotado cuando la candidata supera al sistema base en todas las tareas reservadas y las dos revisiones respaldan la novedad.

El resultado `ExperimentSupported` no significa inteligencia emergente general. Significa únicamente que, bajo el plan, tareas, capacidades, evidencias y revisiones declaradas, se observó una ventaja reproducible que merece investigación adicional. La función evalúa registros suministrados; no ejecuta mecanismos, no verifica por sí sola la autenticidad de las evidencias ni demuestra que las tareas estuvieran realmente ocultas durante el desarrollo.

### Diseño del primer experimento

La primera hipótesis a evaluar es:

> Una abstracción candidata que compone reconocimiento de relaciones y evaluación ternaria de condiciones puede producir una evaluación relacional condicionada que la estructura base, usando esas capacidades por separado, no logra producir en tareas reservadas.

La prueba debe usar tareas generadas después de congelar el plan, entradas que no hayan participado en la composición, el mismo presupuesto de recursos para ambos sistemas y salidas evaluadas con criterios externos previamente definidos. Las tareas deben variar la estructura relacional y las condiciones, no solo cambiar nombres o valores superficiales.

**Criterio de interpretación:** si la base también resuelve las tareas, no hay evidencia de capacidad nueva; si la candidata solo funciona en tareas de desarrollo, hay sobreajuste; si la candidata supera todas las tareas reservadas y revisores independientes respaldan que la solución no estaba codificada previamente, existe evidencia acotada de una capacidad compuesta novedosa. Aun entonces, no se habrá demostrado autonomía para descubrir necesidades, generar mecanismos desde cero ni inteligencia general.
