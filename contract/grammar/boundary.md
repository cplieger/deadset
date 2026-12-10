# Boundary identities

A boundary identity links declarations of different languages that stand for one thing: a proto message and the Go and TypeScript code generated for it, or the two sides of a declared edge. An identity is a typed key, never a symbol reference, and it lives in its own index. A front end writes an edge whose endpoint is an identity with a role; the host makes one node per identity and links every endpoint that matches it. [`graph.md`](graph.md) states the records, and [`graph.schema.json`](../graph.schema.json) the endpoint's members.

## Schemes

An identity is a protocol, a namespace, a canonical name and, for `proto`, a schema file.

| protocol | namespace | name | file |
| --- | --- | --- | --- |
| `proto` | `message`, `enum`, `field`, `value`, `service` or `rpc` | the proto full name; `pkg.Svc/Method` for an RPC | the schema file's import path as the generator wrote it |
| `edge` | the edge's identifier in the edges file | the side's public ref | the empty string |

Two `proto` identities match when their namespaces and names are equal bytewise and their files are equal or one is the other preceded by one or more whole path segments, so `v1/service.proto` matches `proto/v1/service.proto` and not `xv1/service.proto`. Two `edge` identities match when their identifiers are equal. An identity that matches several endpoints links all of them.

## Roles

The role stays on the endpoint, so a match never takes a consumer for an implementer.

| role | written by | meaning |
| --- | --- | --- |
| `declares` | the proto front end, on each proto declaration | the declaration the identity names |
| `binds` | the Go and JS front ends, from each generated declaration that stands for a proto declaration | generated code exists for it; it fires only on the facts `reached`, `test`, `evaluated`, `escaped`, `whole`, `passed` and `used` |
| `uses` | any front end, from a call site of a generated client method | a client call |
| `provides` | the Go front end, to each hand-written method implementing an RPC | the method exists because the RPC does |
| `registers` | the Go front end, at a server registration call | recorded for `explain`: a registration alone is no client call |
| `fallback` | the Go and JS front ends, once per schema file a fallback generated file names, with `scope` `all` or `types` | the file's declarations bind only as a whole: every `declares` node of a matching file whose kind the scope covers is held at tier `exemption`, reason `binding-fallback`; `types` covers every kind but `service` and `rpc` |
| `edge-side` | the host, from each entry of the edges file, for each side | either side live holds the other |

A `fallback` endpoint names its `scope`, and no other endpoint does. A `binds` endpoint may name a `cap`, a class, and no other endpoint does.

## Linking

`binds` and `uses` give the identity's node facts; the node gives them to every matching `declares` node and every `provides` target. The rules fail closed:

1. A proto declaration that no front end in the run binds, and no fallback covers, is held at tier `exemption`, reason `unbound-boundary`, with every method that provides it. A `binds` edge from a generated file whose schema file does not match the declaration's never binds it.
2. A `provides` edge whose RPC no proto declaration in scope declares links nothing, and its method is held at tier `exemption`, reason `unbound-boundary`.
3. Each side of an edges-file entry holds every node of the other side at tier `exemption`, whichever side it is. A side is absent only when its language's front end read the package the ref names completely, in every applicable configuration, and no node carries the ref; then the edge is reported under DS9005 and the other side is held. A side whose package is unread, failed or out of scope never establishes absence.
4. A dead edges-file side, `provides` target or implementer whose finding the publication minimum or a severity withholds reads as live for the other side.
5. A `binds` endpoint that names a `cap` caps the declared proto node at that class: the front end names one for a target of kind `library` (`possible`) and for a binding row that states a cap.
6. A proto member is linked to its container by an `owner` link and a `requires` edge, so a container is never deleted while a member stays.
