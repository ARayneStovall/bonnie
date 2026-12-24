---
tags: [data-structures]
---
# LRU Cache

A cache of fixed size that removes the least recently used item when it is full.

## How it works

A [[Hash Table]] finds an item's node in O(1). A doubly linked list keeps the nodes in order of use. Reading an item moves its node to the front, and the item to remove is at the back.

## Questions to test myself

1. Why does it need both a hash table and a linked list?
2. Why must the list be doubly linked?
