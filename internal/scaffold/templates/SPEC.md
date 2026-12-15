# {{name}}: standing spec

What the product must do today. Each item has an ID and an example; tests
cite it with a comment line `spec: <ID>`. `andon spec` lists which items are
proven. A change may not leave an item unproven that was proven before, and a
new item arrives with its test.

How to write an item: a heading line `### <ID> <title>`, then a short
description with an example. An ID is `B-` for a behaviour or `I-` for an
invariant, then an area in capitals and digits, then a two-digit number:
for example B-LOGIN-01 or I-MONEY-02. A test cites it on a comment line of
its own, starting with `//`, `#`, `--` or `*`, such as `// spec: B-LOGIN-01`.

## Behaviours

## Invariants

## Judged by a person
