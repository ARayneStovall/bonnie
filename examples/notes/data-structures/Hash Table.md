---
tags: [data-structures]
---
# Hash Table

Stores key and value pairs. A hash function turns a key into a position in an array of buckets, so lookup, insert and delete take O(1) time on average.

## Collisions

Two keys can land in the same bucket. Chaining keeps a small list in each bucket. Open addressing puts the second key in another free bucket.

## Cost

The load factor is the number of entries divided by the number of buckets. As it rises, collisions become common and lookups slow down, so the table is resized and every key is placed again. With many collisions a lookup can take O(n).

## Related

- [[Heap]]
- [[LRU Cache]]

## Questions to test myself

1. Why is a lookup O(1) on average but O(n) in the worst case?
2. What are two ways to handle a collision?
3. Why does a table have to place every key again when it grows?
