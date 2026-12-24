---
tags: [algorithms, graphs]
---
# Dijkstra's Algorithm

Finds the shortest path from one point of a graph to every other. It always settles the closest unsettled point next, using a [[Heap]].

## Cost

With an adjacency list and a heap it takes O((V + E) log V) time, where V is the number of points and E the number of edges.

## Limits

It fails when an edge has a negative weight, because a point already settled could later be reached more cheaply. Use [[Bellman-Ford]] then.

## Questions to test myself

1. Why can a negative edge give a wrong answer?
2. What is the heap used for?
