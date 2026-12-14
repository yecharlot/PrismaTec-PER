

## Ejecutor de experimentos pareados 0.1

`arkea.RunPairedTrials` ejecuta implementaciones concretas mediante el contrato `CapabilityExecutor`:

- Cada tarea holdout contiene entrada congelada, perfil de presupuesto y límite temporal.
- La implementación base y la candidata reciben copias idénticas de los mismos bytes de entrada y el mismo límite temporal declarado.
- El ejecutor registra el resultado Zyrion, huella SHA-256 de la salida, capacidades declaradas como utilizadas y referencias a artefactos de evidencia.
- Los errores de ejecución no se convierten en éxito ni en falsedad: interrumpen la corrida y deben investigarse.
- Los ejecutores deben respetar la cancelación del contexto y no modificar la entrada.

Esto cierra una brecha del protocolo anterior: ya no es necesario inventar manualmente las observaciones para probar el flujo de ejecución. Sin embargo, el ejecutor todavía no verifica la honestidad de las capacidades declaradas, la autenticidad de las evidencias ni la independencia de revisores. Esas garantías requieren aislamiento, captura verificable de recursos y artefactos, y revisión externa.

Las pruebas automatizadas del ejecutor usan implementaciones controladas para verificar paridad de entradas, presupuestos, huellas y propagación de errores. No son resultados experimentales de ARKEA ni evidencia de novedad intelectual. El experimento científico real debe utilizar implementaciones de baseline y candidata previamente congeladas y tareas holdout cuya reserva pueda auditarse.
