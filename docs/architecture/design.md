# Hody's design

Hody's interfaces, the web page (`hody serve`) and the terminal greeting
(`hody` on its own), share one mascot and one colour system. This note
records the choices and the reasons, so changes can keep to them.

## The mascot

Hody is a pink hoodie whose eyes peek out of the hood: it looks, and never
touches. The eyes carry state on the web page: they search side to side
while a diagnosis runs, squint at a blocked fix or a stopped run, and
blink otherwise. In the terminal the same hoodie is pixel art, two pixel
rows per line with half-block characters so the pixels stay square.

Garment details are used only where they mean something: the seven steps
are knots on a drawstring (a real sequence, so the knots are numbered),
the fix verdict is a woven care label, and the home page's promises are
the care instructions.

## Colour: one job per colour

Built in OKLCH, where equal lightness numbers look equally light, on the
indigo hue 286. Roughly 60% fabric, 30% thread, 10% puff.

| Token | Dark | Light | Its one job |
|---|---|---|---|
| `--fabric` | `#1c1938` | `#f4f2fb` | The page (about 60%) |
| `--pocket` | `#28244b` | `#ffffff` | Raised panels |
| `--well` | `#16132d` | `#fbf9fe` | Recessed: inputs, code |
| `--seam` | `#3f3a6d` | `#dad3e9` | Dividers only, never the edge of a control |
| `--edge` | `#7d77b3` | `#776e94` | Edges of things you click or type into |
| `--thread` | `#f1ebdc` | `#211e3c` | Text (about 30%): warm on cool |
| `--dim` | `#b4adc2` | `#5d5574` | Quiet text |
| `--puff` | `#ff7ab5` | `#c2337c` | Hody and actions: wordmark, headings, buttons, links, the active step, "working on it" (about 10%) |
| `--cord` | `#ffd166` | `#f6c343` | Decoration only (print offset, drawstrings), plus the keyboard focus ring |
| `--ok` | `#71ddaf` | `#037c58` | Looks safe; secrets hidden |
| `--warn` | `#ffa746` | `#9f5700` | Check it first; flagged lines |
| `--bad` | `#fb5c3d` | `#c12b09` | Blocked; stopped; refused |

Rules the palette follows:

- **Meaning is never colour alone.** Every status colour sits next to its
  word ("Looks safe", "Check it first", "Blocked"), or a "!" on a stopped
  step (WCAG 1.4.1).
- **Decoration never carries meaning.** Yellow is the print offset and the
  drawstrings; it no longer marks done steps, running work or warnings.
  Done steps are neutral thread; running work is puff, Hody at work.
- **Brand and danger stay apart.** Puff (hue 354, lightness 0.75) and bad
  (hue 33, lightness 0.68) differ in hue and in lightness, so a pink active
  step never reads as a red stopped one. Warn (hue 65) is orange, set off
  from the decorative yellow (hue 86).
- **Contrast, checked in both schemes:** all text at least 4.5:1 (lowest
  4.64:1); the edges of inputs and toggles at least 3:1 (lowest
  3.57:1, WCAG 1.4.11). Dividers (`--seam`) are decorative and
  never the only edge of a control.
- **Surfaces step in lightness:** well 0.205, fabric 0.235, pocket 0.285,
  seam 0.38, so depth reads the same everywhere.
- The mascot keeps its own colours in both schemes; in light, the print
  offset darkens to gold so it still shows on pale paper.

## Type

Bagel Fat One, a puffy rounded face that looks like the raised puff print
on streetwear, for the wordmark, headlines and the verdict word only. The
system's own sans serif for reading, a monospace for evidence and diffs.
The font is a 22 KB Latin subset embedded in the binary (SIL OFL).

## Constraints

The main pages (`/` and `/s/{id}`) run no JavaScript and load nothing from
another origin: the stylesheet, icon and font come from Hody itself, and the
Content-Security-Policy allows nothing else. Only `/voice` enables
same-origin JavaScript (`/static/voice.js`) for browser microphone capture and
WAV playback, still loading nothing from external origins
(`TestSecurityHeaders` checks both policies).
Showing the namespace field only for Kubernetes uses CSS `:has()`; where
a browser lacks it, the field simply stays visible. Motion is limited to
the mascot's eyes and the active step, and stops under
`prefers-reduced-motion`.

In the terminal, the greeting uses the richest colours the terminal
reports (`COLORTERM=truecolor`, then 256 colours, then the basic 16), and
drops the art for `NO_COLOR`, dumb terminals and pipes.
