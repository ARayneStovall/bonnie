---
tags: [algorithms]
---
# Binary Search

Finds a value in a sorted list by halving the range that could hold it. It takes O(log n) time.

## Pitfalls

The list must be sorted. Move past the middle item each time (mid + 1 or mid - 1), or the loop can run forever.

## Questions to test myself

1. What has to be true of the list for binary search to work?
2. How can the loop end up running forever?
