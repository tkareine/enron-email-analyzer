# Agent instructions

Your answer should include references to sources.

## Documentation

Don't change files in the [doc](doc) directory without the
developer's acceptance. Propose the change, explain why it's needed,
and wait for the developer to accept it before you edit the file.

When documentation and existing code disagree, follow the conventions
used in the existing code, and in your final reply point out each
inconsistency you found between the documentation and the code.

## Testing

Implement every feature test-first, in two phases, following the
_Testing_ section of [doc/design.md](doc/design.md).

### Phase 1: Tests

1. Write automated tests that specify the behavior for the design and
   the [OpenAPI description](doc/openapi-v1.yaml): endpoints, status
   codes, response bodies, domain rules, and edge cases. Write no
   implementation code beyond the minimal stubs the tests need to
   compile.
2. Run the tests and confirm they fail for the expected reason.
3. Present the tests to the developer and revise them based on their
   feedback. Repeat until the developer accepts them.

### Phase 2: Implementation

4. Write the least implementation code that makes the accepted tests
   pass, then refactor with the tests passing.
5. Don't change accepted tests. If one seems wrong, or the design
   doesn't cover a behavior, stop and explain the problem to the
   developer, then wait for them to accept the change before you edit
   the test.

A feature is done only when code linting passes (`make lint-go`) and the
feature's accepted tests pass (`make test`).
