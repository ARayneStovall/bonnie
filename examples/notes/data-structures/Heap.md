---
tags: [data-structures]
---
# Heap

A binary tree kept in an array, where every parent is no larger than its children (a min-heap). The smallest item is always at the front.

## Cost

Looking at the smallest item is O(1). Push and pop are O(log n), because an item moves at most the height of the tree. Heapify turns an unordered array into a heap in O(n), because most items are near the bottom and have little distance to move.

## When to use it

Use a heap when you keep needing the smallest item while new ones arrive, such as picking the next task by priority, or in [[Dijkstra's Algorithm]]. To sort everything once, sorting is simpler.

## Questions to test myself

1. Why is heapify O(n) when a single push is O(log n)?
2. When would you choose a heap over sorting the whole list?
