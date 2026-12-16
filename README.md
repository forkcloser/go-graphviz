# go-graphviz [![ci](https://github.com/forkcloser/go-graphviz/actions/workflows/ci.yaml/badge.svg)](https://github.com/forkcloser/go-graphviz/actions/workflows/ci.yaml)

Go bindings for Graphviz

## About this fork

A fork of [github.com/goccy/go-graphviz](https://github.com/goccy/go-graphviz),
maintained by forkcloser. The library is the same: Graphviz compiled to
WebAssembly, run on wazero, no C toolchain and no system Graphviz. The
upstream `dot` command is not part of this module; forkcloser ships its own,
[github.com/forkcloser/dot](https://github.com/forkcloser/dot), as a static
binary with every layout and format of the library.
What this fork fixes and changes that upstream does not have is the table in
[`UPSTREAM.md`](./UPSTREAM.md), beside the fork point and what was taken from
upstream since.

<img src="https://user-images.githubusercontent.com/209884/90976476-64e84000-e578-11ea-9596-fb4a7d3b11a6.png" width="400px"></img>

# Features

The embedded Graphviz is the first three numbers of the version of the `graphviz` entry in [pins.yaml](./pins.yaml), the [packcloser/graphviz](https://github.com/packcloser/graphviz) release the module links; `graphviz.Version()` asks the module itself.

- Pure Go Library
- No need to install Graphviz library ( ~`brew install graphviz`~ or ~`apt-get install graphviz`~ )
  - The Graphviz library has been converted to WebAssembly (WASM) and embedded it, so it works consistently across all environments
- Supports encoding/decoding for DOT language
- Supports custom renderer for custom format
- Supports setting graph properties in a type-safe manner

## Supported Layout

`circo` `dot` `fdp` `neato` `nop` `nop1` `nop2` `osage` `patchwork` `sfdp` `twopi`

The embedded Graphviz is [packcloser/graphviz](https://github.com/packcloser/graphviz)'s
library, built without a triangulation library (no `HAVE_GTS`) and without the
IPSEP solver (no `IPSEPCOLA`). A `dot` built with both, as Homebrew's is, lays
these out differently:

- `overlap=false` removes overlaps by the Voronoi method, where such a `dot`
  uses prism, so the layout is another. This holds for `neato`, `fdp` and
  `sfdp`.
- `overlap=prism`, with or without its number, is ignored with the warning
  `Overlap value "prism" unsupported - ignored`, and does what `overlap=false`
  does.
- `sfdp` removes no overlaps unless told to: its default is prism in such a
  `dot` and nothing here, so its nodes can overlap. `overlap=false`,
  `overlap=scale` and `overlap=voronoi` remove them.
- `mode=ipsep` is ignored by `neato` with the warning `Illegal value ipsep for
  attribute "mode"`, and the layout is the default mode's.

`sfdp` also places its nodes elsewhere than a native `dot` does for the same
graph, overlap removal aside: Graphviz's sfdp starts from positions drawn from
the C library's `rand()`, and the module carries its own C library. The layout
is the same from one run to the next.

## Supported Format

`dot` `svg` `png` `jpg`

The above are the formats supported by default. You can also add custom formats.

## Fonts

Labels are measured for the layout and drawn with the fonts installed on the
machine, as Graphviz's own tools do, so text fits its node in every format, and
the same graph can lay out slightly differently on two machines with different
fonts, or against a native Graphviz on the same machine, whose pango plugin
measures the same font through a different text engine (a node a point wider
or narrower). A font name resolves the way Graphviz resolves it: a PostScript name such
as `Times-Roman` or `Helvetica-Bold`, a family with style words (`DejaVu Sans
Bold`, `Arial:italic`), or a list of them, looked up among the installed fonts by
name, with the metric-compatible substitutes Graphviz knows (Arial for Helvetica,
the Liberation and TeX Gyre faces). An installed font is found by each of its
family names, in whatever language its file has them, and matched by its style,
read from the words of its style name in English (`Bold`, `Light Italic`) and from
the numbers its file states (its OS/2 table). The weight is the word's where the
name says one, or the number's when that is less than a step (100) from it, as
the finer of the two; where the name says none, or says it in another language,
it is the number's. Slant and width are the words' or the numbers', whichever
states one. Some fonts hold a face this library cannot draw with (the regular of
macOS's Helvetica Neue is one): such a family gives way to the next one named,
and answers with another of its faces only when no family has the one asked for.
Where nothing installed answers, the embedded
Go fonts stand in, in regular, bold, italic and monospace cuts. Those cover
Latin, Greek and Cyrillic: a label in another script, CJK among them, draws as
boxes on a machine with no font for it, unless a `FontLoader` (`SetFontLoader`)
supplies one.

A name is read against the fonts there are, and in three places that is not how
Graphviz's own Pango plugin reads it, each for a name that plugin sends to
another font than the one written:

- A family whose own name ends in a word a style could be (`Times New Roman`,
  `Arial Black`) is found by its name, with a style after it or none, when it
  is a family there is. Graphviz takes `Roman` for a style and looks for a
  family `Times New`, unless a comma follows the name (`Times New Roman,`).
- A weight may be written in two words (`Semi Bold`, `Ultra Light`). Graphviz
  reads it with a hyphen or as one word (`Semi-Bold`), and takes the first of
  two words for the family's.
- In a list, the style words of an earlier entry count when the last entry
  has none: `Helvetica Bold, Inter` is bold. Graphviz reads style words after
  the whole list only (`Inter, Helvetica Bold`).

A node whose label is set in such a name is sized here for the font the name
says, and by Graphviz's own tools for the font they fall back to.

A font can also be named by the path of its file (`fontname="/fonts/face.ttf"`).
The file is read from the file system `SetFileSystem` names, as a node image
is, and from the machine when none is named.

Fonts are read from the platform's directories: on macOS `~/Library/Fonts`,
`/Library/Fonts` and `/System/Library/Fonts`; on Windows the system and the
user's `Fonts` folders; on Linux and the BSDs `~/.fonts`, then `fonts` under
`XDG_DATA_HOME` (`~/.local/share/fonts` when it is unset) and under each
`XDG_DATA_DIRS` entry (`/usr/local/share/fonts` and `/usr/share/fonts` when it
is unset); on Android `/system/fonts`. A directory, or a font file, that is a
symbolic link is read through the link.

# Installation

```bash
$ go get github.com/forkcloser/go-graphviz
```

# Synopsis

## 1. Write DOT Graph in Go

```go
package main

import (
  "bytes"
  "context"
  "fmt"
  "log"

  "github.com/forkcloser/go-graphviz"
)

func main() {
  ctx := context.Background()
  g, err := graphviz.New(ctx)
  if err != nil { panic(err )}

  graph, err := g.Graph()
  if err != nil { panic(err) }
  defer func() {
    if err := graph.Close(); err != nil { panic(err) }
    g.Close()
  }()
  n, err := graph.CreateNodeByName("n")
  if err != nil { panic(err) }

  m, err := graph.CreateNodeByName("m")
  if err != nil { panic(err) }

  e, err := graph.CreateEdgeByName("e", n, m)
  if err != nil { panic(err) }
  e.SetLabel("e")

  var buf bytes.Buffer
  if err := g.Render(ctx, graph, graphviz.GV, &buf); err != nil {
    log.Fatal(err)
  }
  fmt.Println(buf.String())
}
```

## 2. Parse DOT Graph

```go
path := "/path/to/dot.gv"
b, err := os.ReadFile(path)
if err != nil { panic(err) }
graph, err := graphviz.ParseBytes(b)
```

A text may hold several graphs. `ParseBytes` reads the first and nothing of
what follows it; `ParseAll` reads each in turn, and ends on the error of a
part Graphviz cannot read:

```go
for graph, err := range graphviz.ParseAll(b) {
	if err != nil { panic(err) }
	// lay out and render graph
	graph.Close()
}
```

## 3. Render Graph

```go
ctx := context.Background()
g, err := graphviz.New(ctx)
if err != nil { panic(err) }

graph, err := g.Graph()
if err != nil { panic(err) }

// create your graph

// 1. write encoded PNG data to buffer
var buf bytes.Buffer
if err := g.Render(ctx, graph, graphviz.PNG, &buf); err != nil { panic(err) }

// 2. get as image.Image instance
image, err := g.RenderImage(ctx, graph)
if err != nil { panic(err) }

// 3. write to file directly
if err := g.RenderFilename(ctx, graph, graphviz.PNG, "/path/to/graph.png"); err != nil { panic(err) }
```

# Development

Every task runs through [`just`](https://just.systems): `just lint`, `just test`,
`just fix`, `just wasm`, `just bindings`; `just --list` shows the rest. Tools are
pinned by [aqua](https://aquaproj.github.io/) and the shared conventions come
from [limen](https://github.com/farcloser/limen) (see `AGENTS.md`).

`just test` first fetches Graphviz's own `dot` of the release the module is
built from (`just oracle`: a build by [packcloser/graphviz](https://github.com/packcloser/graphviz),
pinned and verified per platform in [pins.yaml](./pins.yaml)), and the tests
compare the module's output with it. Under `just test` a missing or mismatched
`dot` fails; a bare `go test` uses a `dot` on `PATH` of the same release, or
skips those tests.

# How it works

1. Generates bindings between Go and C from [Protocol Buffers file](./internal/wasm/bind.proto) with `just bindings`.
2. Builds `graphviz.wasm` with `just wasm` ([internal/wasm/build/build.sh](./internal/wasm/build/build.sh)):
   the C bridge compiled to `wasm32-wasip1` by a pinned wasi-sdk, linked
   against the Graphviz library [packcloser/graphviz](https://github.com/packcloser/graphviz)
   releases (Graphviz and expat, with the changes its `UPSTREAM.md` lists) and
   shrunk by a pinned binaryen, every input fetched by version and checked
   against the digests in [pins.yaml](./pins.yaml). No container: the build is
   reproducible, and CI rebuilds the committed blob on Linux and macOS and
   compares the bytes.
3. The `cgraph` and `gvc` packages mirror Graphviz's libcgraph and libgvc over the `internal/wasm` package: the graph, and Graphviz's own sequence, a context and a layout its caller makes, renders and frees, with the plugins a render is made of.
4. The `graphviz` package is the one a program imports: an instance that lays a graph out, renders it and frees the layout in one call, and all of `cgraph` under its own names. Of `gvc` it names the errors its functions return and the font loader; a program that writes a plugin, or makes and frees a layout itself, imports `gvc` as well.

Graphviz runs as one WebAssembly module for the process. If a graph makes it
trap (a stack it overflows, an access outside its memory), that call and every
call after it return `graphviz.ErrTrapped` (a getter, which has no error to return,
its zero value), and the process has to be restarted to render again: a trap leaves Graphviz's state half-updated, so no call is let in
to draw from it, and no fresh module takes its place, since every graph and
context a caller holds lives in the one that trapped.

A render during which Graphviz reports an error and goes on, a record or an
HTML label it cannot read for one, is written whole, and `Render` then returns
that error, a `graphviz.ErrReported`. `RenderImage` returns its image with it, and
`RenderFilename` has written its file. Any other error of Graphviz's is a
render that failed, with nothing written.

Graphviz's `dot`, from 16.1.2, renders nothing for a graph whose layout
reported an error, as it does for a label, and still writes a rendering it
reported an error during. A program that wants the same lays out and renders
in two calls, held together so that no other goroutine's layout comes between
them:

```go
err := gvc.Exclusive(ctx, func() (err error) {
	// A layout that reported an error is on the graph, to free like any other.
	defer func() { err = errors.Join(err, c.FreeLayout(ctx, graph)) }()

	if err := c.Layout(ctx, graph, "dot"); err != nil {
		return err // a gvc.ErrReported among them: laid out, and not rendered
	}

	return c.RenderData(ctx, graph, "svg", &out)
})
```

`c` is a `gvc.Context` (`gvc.New`). `gvc.Exclusive` is also how one layout is
rendered in several formats.
What Graphviz only warns of goes to the writer `SetWarningWriter` names.

# License

MIT, see `LICENSE`.

`internal/wasm/graphviz.wasm` holds Graphviz and expat, at the versions of the
packcloser/graphviz release `pins.yaml` names: Graphviz is under the Eclipse Public License 2.0
(`LICENSE-graphviz`), expat under the MIT license (`LICENSE-expat`). Two parts of Graphviz are
under terms of their own: its elliptic arcs (`lib/common/ellipse.c`, `LICENSE-ellipse`) and its
random numbers (randomkit, `LICENSE-randomkit`). Each file is the notice that release ships, byte
for byte, which the build of the module checks.

The module also holds parts of the C library the wasi-sdk links it with, wasi-libc. Two of them
are under terms that ask for their notice: musl, under the MIT license (`LICENSE-musl`), and
cloudlibc, under a two-clause BSD license (`LICENSE-cloudlibc`). Each file is wasi-libc's notice
at the commit the pinned wasi-sdk is built from, which the build of the module checks.
