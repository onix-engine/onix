# 2048

A 2048 game built with the Onix module system and HTML/CSS UI. The example
uses the engine repository's Go module and a 540 × 850
logical viewport that scales while preserving its aspect ratio.

From the engine repository root, enter the example directory and run:

```sh
cd examples/2048
go run .
```

- Use the arrow keys, WASD, on-screen direction buttons, or swipe across the board
  to move tiles.
- Matching tiles merge, adding the merged value to the score. Each tile can merge
  only once per move.
- Each valid move spawns a 2 (90% chance) or a 4 (10% chance). Moves that leave the
  board unchanged do not spawn tiles.
- Press Z or click the undo button to restore the previous board, score, and
  random state. One level of undo is available.
- Press R or click the new-game button to restart. The session's best score
  survives restarts and resets when the application exits.
- After reaching 2048, click the continue button or press Enter to keep playing.
  When no moves remain, undo the last move or start a new game.

Project data and HTML live under `resources/`. Game state, merge rules, and input
handling live under `resources/game/`. Fixed-size arrays hold the board, line
buffers, and undo snapshot. Movement logic performs no heap allocations, and
the UI reuses DOM handles to update text and attributes.

Release builds use the glyph positions from HTML layout and the bundled
TrueType outlines. The project enables `omitUnusedTextLayout` and
`omitUnusedCFFGlyphs` in `resources/packages.json`. Disable the first option
when adding Go-created labels and the second when relying on CFF system fonts.

The board uses CSS flex layout and handles swipes in the game module.
Release builds enable `omitUnusedUILayout` and `omitUnusedUIScroll` in
`staticScene`. Turn off the corresponding option before creating native layout
components or scroll areas from Go. The builder checks authored scenes and
static HTML for these features.

Release builds enable `staticHTML` in `resources/packages.json`. The packager
checks all shipped HTML and CSS, including rules for classes the game toggles,
and omits unused text editing, select controls, Grid, table layout, CSS motion,
gradients, box shadows, filters, image loading, CSS-wide keywords and `calc()`. Leave
this option off for projects that introduce new HTML or CSS features from Go
code or downloaded content at runtime.

The example enables `precompileHTML` and `omitHTMLSource`. Release builds ship
the parsed DOM and stylesheet in `base.dat`, including typed constants for
fixed CSS values. Font- and viewport-relative lengths resolve during layout.
Each mounted instance owns
its DOM and can change text, classes and attributes normally. Projects that
parse new markup or stylesheets at runtime should keep this option off.

From the engine repository root, validate the project, regenerate registration
code, and run the targeted tests:

```sh
go run ./editor/cmd/onix check ./examples/2048
go run ./editor/cmd/onix generate ./examples/2048
go test ./examples/2048 ./examples/2048/resources/game
```

Visual acceptance is manual, following the repository guidelines.

## Bundled fonts

The HTML surface uses regular and bold Noto Sans SC subsets so Web builds can
render Chinese text, numbers and arrows without access to system font files.
Both subsets and their [license](resources/game/fonts/OFL.txt) ship with the game.

After adding new characters to the UI, regenerate the subsets from the
repository root with FontTools 4.68.0. The project test checks both fonts.

```sh
game=examples/2048/resources/game
for weight in Regular Bold; do
  python3 -m fontTools.subset "testdata/fonts/Noto_Sans_SC/static/NotoSansSC-$weight.ttf" \
    --unicodes=U+0020-007E --text-file="$game/game.html" --text-file="$game/mod.go" \
    --name-IDs='*' --name-languages='*' --notdef-outline --recommended-glyphs \
    --output-file="$game/fonts/NotoSansSC-$weight.ttf"
done
```
