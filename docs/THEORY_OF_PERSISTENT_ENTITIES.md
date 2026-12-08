# Teoría de Entidades Persistentes / Theory of Persistent Entities

## ES

Una Persistent Entity es una unidad computacional que conserva identidad, memoria, historia, autoridad, capacidades, invariantes y potencial de evolución a través de cambios de proceso, nodo, aplicación y versión. No equivale a una fila durable ni a un objeto residente en memoria: su continuidad incluye quién puede proponer cambios y bajo qué reglas son legítimos.

La entidad es soberana respecto de su evolución, pero no omnipotente: las propuestas pueden ser rechazadas por autenticación, autoridad, capacidad, invariantes o gobernanza. El runtime es el mecanismo que hace exigible esa frontera. Aplicaciones y servicios coordinan; no sustituyen la decisión de la entidad.

La continuidad se representa como una cadena de versiones y evidencia causal. Cada transición enlaza el estado anterior, actor, versión y estado resultante. La historia permite reconstruir por qué cambió la entidad; no implica que todo diseño deba adoptar Event Sourcing convencional ni que la historia reemplace la memoria actual.

RootCID representa continuidad conceptual. NodeID expresa custodia y PeerID transporte. La independencia de esos planos permite migración y recuperación sin cambiar identidad conceptual.

## EN

A Persistent Entity is a computational unit that retains identity, memory, history, authority, capabilities, invariants, and potential for evolution across process, node, application, and version changes. It is not equivalent to a durable row or an in-memory object: continuity includes who may propose changes and under which rules they are legitimate.

The entity is sovereign over its evolution, but not omnipotent: proposals can be rejected by authentication, authority, capability, invariants, or governance. The runtime is the mechanism that enforces this boundary. Applications and services coordinate; they do not replace the entity's decision.

Continuity is represented as a sequence of versions and causal evidence. Each transition links prior state, actor, version, and resulting state. History allows reconstruction of why the entity changed; this does not require conventional Event Sourcing or make history a replacement for current memory.

RootCID represents conceptual continuity. NodeID expresses custody and PeerID transport. Independence between these planes enables migration and recovery without changing conceptual identity.
