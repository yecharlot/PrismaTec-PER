

## Ejecutor de experimentos pareados 0.1

`arkea.RunPairedTrials` ejecuta implementaciones concretas mediante el contrato `CapabilityExecutor`:

- Cada tarea holdout contiene entrada congelada, perfil de presupuesto y límite temporal.
- La implementación base y la candidata reciben copias idénticas de los mismos bytes de entrada y el mismo límite temporal declarado.
- El ejecutor registra el resultado Zyrion, huella SHA-256 de la salida, capacidades declaradas como utilizadas y referencias a artefactos de evidencia.
- Los errores de ejecución no se convierten en éxito ni en falsedad: interrumpen la corrida y deben investigarse.
- Los ejecutores deben respetar la cancelación del contexto y no modificar la entrada.

Esto cierra una brecha del protocolo anterior: ya no es necesario inventar manualmente las observaciones para probar el flujo de ejecución. Sin embargo, el ejecutor todavía no verifica la honestidad de las capacidades declaradas, la autenticidad de las evidencias ni la independencia de revisores. Esas garantías requieren aislamiento, captura verificable de recursos y artefactos, y revisión externa.

Las pruebas automatizadas del ejecutor usan implementaciones controladas para verificar paridad de entradas, presupuestos, huellas y propagación de errores. No son resultados experimentales de ARKEA ni evidencia de novedad intelectual. El experimento científico real debe utilizar implementaciones de baseline y candidata previamente congeladas y tareas holdout cuya reserva pueda auditarse.


## Motores intelectuales recursivos (RIE) 0.1

ARKEA introduce un registro de contratos de motores intelectuales:

- Cada motor declara naturaleza intelectual, versión, capacidades, entradas requeridas, salidas, restricciones y referencias de evidencia.
- La selección exige coincidencia exacta de naturaleza y cobertura de entradas, salidas y capacidades.
- No se utilizan puntuaciones de similitud ni sustitución semántica implícita.
- La selección es una evaluación de compatibilidad; no instancia código ni crea un motor nuevo.
- En esta etapa existe un contrato para seleccionar motores registrados. La generación autónoma de implementaciones especializadas todavía no está implementada.

## Interfaz MCP nativa 0.1

Se incorpora `arkea/mcp` y el ejecutable `cmd/arkea-mcp`. El servidor utiliza transporte stdio con mensajes JSON-RPC delimitados por línea y expone:

- `arkea.describe`: describe naturaleza, capacidades y límites.
- `arkea.reason`: ejecuta razonamiento relacional acotado sobre hechos y reglas explícitos.
- `arkea.generate_candidate`: propone una candidata provisional de abstracción.

El servidor no expone herramientas para commit PER, transferencia de custodia, modificación de entidades ni autorización. Las herramientas de razonamiento y generación son propuestas sin efectos persistentes.

El servidor es una primera implementación MCP mínima y acotada, no una certificación completa de conformidad con todas las capacidades opcionales del protocolo. La autenticación/autorización de clientes, transporte HTTP remoto, negociación avanzada, notificaciones de progreso y aislamiento de herramientas quedan fuera de esta etapa. El transporte stdio debe ejecutarse bajo el control del host MCP; no debe exponerse directamente a una red no confiable.

Un modelo conectado puede solicitar operaciones, pero su identidad de modelo o sesión MCP no se convierte en identidad PER ni en autoridad sobre un organismo digital.


### Conexión desde un host MCP

Desde la raíz del repositorio, el proceso stdio puede iniciarse con:

```sh
go run ./cmd/arkea-mcp
```

El host MCP debe configurarlo como proceso hijo y mantener stdin/stdout reservados al protocolo; los diagnósticos del proceso se envían a stderr. El cliente no debe exponer el proceso directamente a una interfaz de red.

La selección de motores de RIE se ofrece como herramienta `arkea.select_engine`. En esta versión el conjunto de descriptores se entrega en cada solicitud: todavía no existe un registro persistente y versionado de motores ni generación automática de implementaciones especializadas. La herramienta verifica compatibilidad declarada, no la corrección interna del código que implementa el motor.
