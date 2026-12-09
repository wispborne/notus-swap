// One colour per model, the same on every page.
//
// The server gives each model a colour once and keeps it (model_colors in
// internal/api/colors.go), so colours stay the same across restarts, config
// edits and browsers. They arrive with every status poll. A new model gets a
// colour its neighbours in llama-swap's config don't have, and that the fewest
// config models use. A model without a stored colour yet falls back to one
// picked from its name.
//
// The palette was checked on the surface colour #21242B. The first nine are
// given out automatically (autoColors): every pair of them differs by at
// least ΔE 11 (OKLab ×100) for normal vision, and neighbours pass the
// colour-blindness checks too. The other nine can only be picked by the user;
// each differs from all eighteen by at least ΔE 9.9. The palette's length must
// match paletteSize in colors.go.
//
// The user can pick another palette colour, a colour of their own, and a
// shape for any model, on the Settings page or in the Models page's detail.
// The shape and own colour are kept in the model_marks setting, and arrive
// with the status poll too.
//
// Every function here takes a model ID or an alias; an alias gets its
// model's colour and shape.
import { modelId } from './modelIds.svelte'
import { peerMarksKey, peerModel } from './peerModels'

export const palette = [
  '#40d7a3', '#b69cff', '#f0b85a', '#5b8cff', '#ff7a9a', '#18ffff', '#e95cf0', '#c4e36b', '#ff5a36',
  '#e6e6e6', '#8f98a8', '#7cc7ff', '#8a5cff', '#ffb8d0', '#d6487a', '#ff8a2a', '#c99a72', '#2fae6e',
]
/** How many palette colours are given out automatically. Matches autoColors in colors.go. */
export const autoColors = 9

let stored = $state<Record<string, number>>({})

/** The colour outside the palette (`#rrggbb`) and the shape a model was given, if any. */
export interface Mark {
  color?: string
  shape?: Shape
}
let marks = $state<Record<string, Mark>>({})

/**
 * The shapes a model's dot can take, drawn on an 8 by 8 pixel grid. Their
 * corners are rounded by about a pixel, and each is centred up and down.
 * Shapes must match `shapes` in colors.go.
 */
export const shapes = {
  circle: { name: 'Circle', d: 'M4 0a4 4 0 1 1 0 8a4 4 0 1 1 0-8z' },
  square: { name: 'Square', d: 'M1 2Q1 1 2 1L6 1Q7 1 7 2L7 6Q7 7 6 7L2 7Q1 7 1 6z' },
  diamond: { name: 'Diamond', d: 'M3.29 .71Q4 0 4.71 .71L7.29 3.29Q8 4 7.29 4.71L4.71 7.29Q4 8 3.29 7.29L.71 4.71Q0 4 .71 3.29z' },
  triangle: { name: 'Triangle', d: 'M3.4 1.54Q4 .5 4.6 1.54L7.4 6.46Q8 7.5 6.8 7.5L1.2 7.5Q0 7.5 .6 6.46z' },
  triangle_down: { name: 'Triangle, pointing down', d: 'M.6 1.54Q0 .5 1.2 .5L6.8 .5Q8 .5 7.4 1.54L4.6 6.46Q4 7.5 3.4 6.46z' },
  triangle_left: { name: 'Triangle, pointing left', d: 'M5.96 .6Q7 0 7 1.2L7 6.8Q7 8 5.96 7.4L1.04 4.6Q0 4 1.04 3.4z' },
  triangle_right: { name: 'Triangle, pointing right', d: 'M1 1.2Q1 0 2.04 .6L6.96 3.4Q8 4 6.96 4.6L2.04 7.4Q1 8 1 6.8z' },
  plus: { name: 'Plus', d: 'M3 1Q3 0 4 0Q5 0 5 1L5 2.65Q5 3 5.35 3L7 3Q8 3 8 4Q8 5 7 5L5.35 5Q5 5 5 5.35L5 7Q5 8 4 8Q3 8 3 7L3 5.35Q3 5 2.65 5L1 5Q0 5 0 4Q0 3 1 3L2.65 3Q3 3 3 2.65z' },
  cross: { name: 'Cross', d: 'M.7 .7Q1.4 0 2.11 .71L3.75 2.35Q4 2.6 4.25 2.35L5.89 .71Q6.6 0 7.3 .7Q8 1.4 7.29 2.11L5.65 3.75Q5.4 4 5.65 4.25L7.29 5.89Q8 6.6 7.3 7.3Q6.6 8 5.89 7.29L4.25 5.65Q4 5.4 3.75 5.65L2.11 7.29Q1.4 8 .7 7.3Q0 6.6 .71 5.89L2.35 4.25Q2.6 4 2.35 3.75L.71 2.11Q0 1.4 .7 .7z' },
  star: { name: 'Star', d: 'M3.58 1.36Q4 .24 4.42 1.36L4.95 2.75Q5.03 2.97 5.26 2.98L6.75 3.05Q7.95 3.11 7.01 3.86L5.84 4.79Q5.66 4.93 5.72 5.15L6.12 6.59Q6.44 7.75 5.44 7.09L4.19 6.27Q4 6.14 3.81 6.27L2.56 7.09Q1.56 7.75 1.88 6.59L2.28 5.15Q2.34 4.93 2.16 4.79L.99 3.86Q.05 3.11 1.25 3.05L2.74 2.98Q2.97 2.97 3.05 2.75z' },
  hexagon: { name: 'Hexagon', d: 'M1.7 1.45Q2 1 2.54 1L5.46 1Q6 1 6.3 1.45L7.63 3.45Q8 4 7.63 4.55L6.3 6.55Q6 7 5.46 7L2.54 7Q2 7 1.7 6.55L.37 4.55Q0 4 .37 3.45z' },
  hourglass: { name: 'Hourglass', d: 'M4.71 3.29Q4 4 3.29 3.29L.85 .85Q0 0 1.2 0L6.8 0Q8 0 7.15 .85zM1.2 8Q0 8 .85 7.15L3.29 4.71Q4 4 4.71 4.71L7.15 7.15Q8 8 6.8 8z' },
  // Small pictures.
  heart: { name: 'Heart', d: 'M4.6 7.06Q4 7.5 3.4 7.06L3.37 7.03 1.71 5.7 1.11 5.1 .61 4.46 .23 3.78 .11 3.43 .03 3.07 .01 2.46 .1 2.01 .38 1.43 .81 .97 1.35 .66 1.98 .51 2.63 .54 3.25 .78 3.69 1.11Q4 1.5 4.31 1.11L4.75 .78 5.37 .54 6.02 .51 6.65 .66 7.19 .97 7.62 1.43 7.9 2.01 8 2.7 7.97 3.07 7.77 3.78 7.6 4.12 7.16 4.78 6.29 5.7z' },
  moon: { name: 'Moon', d: 'M6.54 5.36Q7.67 4.97 7.18 6.06L6.66 6.7 6.28 7.03 5.85 7.31 5.4 7.53 4.91 7.68 4.41 7.77 3.91 7.79 3.4 7.75 2.91 7.64 2.43 7.46 1.99 7.22 1.57 6.92 1.21 6.57 .89 6.18 .62 5.75 .42 5.28 .28 4.79 .21 4.29 .2 3.79 .26 3.28 .39 2.79 .59 2.32 .84 1.88 1.15 1.48 1.51 1.12 1.91 .82 2.35 .57 2.82 .38 3.32 .26 3.82 .2 3.34 .89 3.18 1.27 3.01 2.09 3.07 2.93 3.35 3.71 3.57 4.07 4.14 4.69 4.85 5.13 5.65 5.36 6.07 5.39z' },
  bolt: { name: 'Lightning bolt', d: 'M3.12 .54Q3.4 0 4.01 0L5.8 0Q7 0 6.38 1.03L5.52 2.47Q5.2 3 5.82 3L6.3 3Q7.4 3 6.55 3.85L3.25 7.15Q2.4 8 2.77 6.86L3.45 4.76Q3.6 4.3 3.12 4.3L2.4 4.3Q1.2 4.3 1.75 3.23z' },
  drop: { name: 'Drop', d: 'M3.32 .94Q4-.05 4.68 .94L6.1 2.87 6.67 3.85 6.91 4.47 6.98 4.76 6.97 5.44 6.9 5.83 6.6 6.55 6.12 7.17 5.5 7.65 5.15 7.82 4.78 7.95 4 8.05 3.22 7.95 2.5 7.65 2.17 7.43 1.62 6.88 1.4 6.55 1.1 5.83 1.03 5.44 1.02 4.76 1.09 4.47 1.33 3.85 1.9 2.87zM2.93 5.23Q2.9 5.05 2.71 5.05L2.53 5.05Q2.3 5.05 2.32 5.28L2.32 5.29 2.46 5.74 2.71 6.14 3.07 6.45 3.29 6.57Q3.5 6.65 3.57 6.44L3.64 6.24Q3.7 6.05 3.51 5.97L3.3 5.84 3.09 5.62z' },
  sparkle: { name: 'Sparkle', d: 'M3.72 1.17Q4 0 4.28 1.17L4.29 1.21 4.44 1.56 4.8 2.2 5.25 2.75 5.51 2.99 6.11 3.39 6.83 3.72Q8 4 6.83 4.28L6.79 4.29 6.11 4.61 5.8 4.8 5.25 5.25 5.01 5.51 4.61 6.11 4.28 6.83Q4 8 3.72 6.83L3.71 6.79 3.39 6.11 3.2 5.8 2.75 5.25 2.2 4.8 1.89 4.61 1.17 4.28Q0 4 1.17 3.72L1.89 3.39 2.2 3.2 2.75 2.75 3.2 2.2 3.39 1.89z' },
  sun: { name: 'Sun', d: 'M3.44 .75Q3.34 .16 4 .16Q4.66 .16 4.56 .75Q4.46 1.34 4 1.34Q3.54 1.34 3.44 .75zM5.91 1.31Q6.25 .82 6.72 1.28Q7.18 1.75 6.69 2.09Q6.2 2.44 5.88 2.12Q5.56 1.8 5.91 1.31zM1.31 2.09Q.82 1.75 1.28 1.28Q1.75 .82 2.09 1.31Q2.44 1.8 2.12 2.12Q1.8 2.44 1.31 2.09zM.75 4.56Q.16 4.66 .16 4Q.16 3.34 .75 3.44Q1.34 3.54 1.34 4Q1.34 4.46 .75 4.56zM5.54 2.97 5.71 3.29 5.81 3.64 5.85 4 5.81 4.36 5.71 4.71 5.54 5.03 5.31 5.31 5.03 5.54 4.71 5.71 4.36 5.81 4 5.85 3.64 5.81 3.29 5.71 2.97 5.54 2.69 5.31 2.46 5.03 2.29 4.71 2.19 4.36 2.15 4 2.19 3.64 2.29 3.29 2.46 2.97 2.69 2.69 2.97 2.46 3.29 2.29 3.64 2.19 4 2.15 4.36 2.19 4.71 2.29 5.03 2.46 5.31 2.69zM7.25 3.44Q7.84 3.34 7.84 4Q7.84 4.66 7.25 4.56Q6.66 4.46 6.66 4Q6.66 3.54 7.25 3.44zM2.09 6.69Q1.75 7.18 1.28 6.72Q.82 6.25 1.31 5.91Q1.8 5.56 2.12 5.88Q2.44 6.2 2.09 6.69zM5.88 5.88Q6.2 5.56 6.69 5.91Q7.18 6.25 6.72 6.72Q6.25 7.18 5.91 6.69Q5.56 6.2 5.88 5.88zM4 6.66Q4.46 6.66 4.56 7.25Q4.66 7.84 4 7.84Q3.34 7.84 3.44 7.25Q3.54 6.66 4 6.66z' },
  crown: { name: 'Crown', d: 'M1.85 5.6Q1 5.6 .87 4.76L.49 2.39Q.3 1.2 1.07 2.12L1.97 3.2Q2.3 3.6 2.54 3.14L3.44 1.46Q4 .4 4.56 1.46L5.46 3.14Q5.7 3.6 6.03 3.2L6.93 2.12Q7.7 1.2 7.51 2.39L7.13 4.76Q7 5.6 6.15 5.6zM2 7.6Q1 7.6 1 7Q1 6.4 2 6.4L6 6.4Q7 6.4 7 7Q7 7.6 6 7.6z' },
  bell: { name: 'Bell', d: 'M6.7 4.75Q6.7 4.85 6.75 4.94L7.2 5.65Q7.7 6.45 6.5 6.45L5.4 6.45Q4.75 6.45 4.89 7.07L4.87 7.18 4.78 7.4 4.55 7.66 4.23 7.82 4 7.85 3.77 7.82 3.45 7.66 3.22 7.4 3.11 7.07Q3.25 6.45 2.6 6.45L1.5 6.45Q.3 6.45 .8 5.65L1.25 4.94Q1.3 4.85 1.3 4.75L1.3 3.25 1.35 2.6 1.48 2.01 1.71 1.48 2.2 .83 2.62 .51 3.12 .28 3.4 .21 4 .15 4.6 .21 4.88 .28 5.38 .51 5.8 .83 6.29 1.48 6.52 2.01 6.65 2.6 6.7 3.25z' },
  spade: { name: 'Spade', d: 'M3.24 .77Q4 0 4.76 .77L4.89 .88 6.21 2.04 7.1 2.94 7.57 3.56 7.75 3.88 7.97 4.55 7.99 5.12 7.91 5.53 7.76 5.9 7.41 6.35 7.12 6.58 6.59 6.82 6 6.9 5.54 6.86Q4.5 6.3 4.8 7.15Q5.1 8 4 8Q2.9 8 3.2 7.15Q3.5 6.3 2.46 6.86L2 6.9 1.41 6.82 1.05 6.68 .59 6.35 .24 5.9 .09 5.53 .01 5.12 .03 4.55 .25 3.88 .43 3.56 .9 2.94 1.79 2.04z' },
  club: { name: 'Club', d: 'M5.84 2.14Q5.34 3.21 6.51 3.15L6.71 3.22 7.13 3.46 7.31 3.62 7.6 4 7.79 4.45 7.83 4.69 7.83 5.17 7.79 5.41 7.6 5.86 7.47 6.06 7.13 6.4 6.93 6.53 6.48 6.72 5.79 6.77Q4.75 6.29 4.98 7.11Q5.2 7.93 4 7.93Q2.8 7.93 3.02 7.11Q3.25 6.29 2.21 6.77L2 6.78 1.76 6.76 1.29 6.64 .87 6.4 .53 6.06 .4 5.85 .29 5.64 .17 5.17 .17 4.69 .29 4.22 .4 4 .69 3.62 .87 3.46 1.49 3.15Q2.66 3.21 2.16 2.14L2.17 1.69 2.29 1.22 2.53 .8 2.69 .62 2.87 .46 3.29 .22 3.52 .14 4 .08 4.24 .1 4.71 .22 5.13 .46 5.31 .62 5.47 .8 5.71 1.22 5.83 1.69z' },
  ghost: { name: 'Ghost', d: 'M2.12 6.78Q1.87 6.53 1.62 6.78L1.33 7.06Q.8 7.6 .8 6.4L.8 3.6 .83 3.18 1.04 2.38 1.46 1.65 2.05 1.06 2.78 .64 3.58 .43 4.42 .43 5.22 .64 5.6 .83 6.26 1.34 6.54 1.65 6.96 2.38 7.09 2.77 7.2 3.6 7.2 6.4Q7.2 7.6 6.67 7.06L6.38 6.78Q6.13 6.53 5.88 6.78L5.6 7.06Q5.07 7.6 4.54 7.06L4.25 6.78Q4 6.53 3.75 6.78L3.46 7.06Q2.93 7.6 2.4 7.06zM2.08 3.11 2.06 3.4 2.15 3.68 2.34 3.9 2.61 4.02 2.9 4.04 3.17 3.95 3.4 3.76 3.52 3.49 3.54 3.2 3.45 2.93 3.26 2.7 2.99 2.58 2.7 2.56 2.42 2.65 2.2 2.84zM4.46 3.2 4.48 3.49 4.6 3.76 4.83 3.95 5.1 4.04 5.39 4.02 5.66 3.9 5.85 3.68 5.94 3.4 5.92 3.11 5.8 2.84 5.58 2.65 5.3 2.56 5.01 2.58 4.74 2.7 4.55 2.93z' },
  cat: { name: 'Cat', d: 'M.37 1.5Q.4 .3 1.3 1.09L2.65 2.27Q2.8 2.4 2.99 2.34L3.1 2.31 4 2.2 4.45 2.23 5.01 2.34Q5.2 2.4 5.35 2.27L6.7 1.09Q7.6 .3 7.63 1.5L7.68 4.85 7.53 5.5 7.24 6.08 7.06 6.35 6.6 6.81 6.34 7.01 5.74 7.34 4.73 7.64 4 7.7 3.27 7.64 2.26 7.34 1.66 7.01 1.4 6.81 .94 6.35 .76 6.08 .47 5.5 .32 4.85zM2.02 4.52 2.01 4.79 2.09 5.05 2.27 5.26 2.52 5.38 2.79 5.39 3.05 5.31 3.26 5.13 3.38 4.88 3.39 4.61 3.31 4.35 3.13 4.14 2.88 4.02 2.61 4.01 2.35 4.09 2.14 4.27zM4.61 4.61 4.62 4.88 4.74 5.13 4.95 5.31 5.21 5.39 5.48 5.38 5.73 5.26 5.91 5.05 5.99 4.79 5.98 4.52 5.86 4.27 5.65 4.09 5.39 4.01 5.12 4.02 4.87 4.14 4.69 4.35z' },
  mushroom: { name: 'Mushroom', d: 'M7.65 3.15Q7.8 4.2 6.73 4.2L1.27 4.2Q.2 4.2 .35 3.15L.71 2.3 .99 1.89 1.31 1.51 1.69 1.19 2.1 .91 2.55 .69 3.02 .53 3.5 .43 4 .4 4.5 .43 4.98 .53 5.45 .69 5.9 .91 6.31 1.19 6.69 1.51 7.01 1.89 7.29 2.3zM1.96 2.52 1.97 2.77 2.08 3 2.27 3.16 2.52 3.24 2.77 3.23 3 3.12 3.16 2.92 3.24 2.68 3.23 2.43 3.12 2.2 2.93 2.04 2.68 1.96 2.43 1.97 2.2 2.08 2.04 2.27zM4.85 2.2 4.89 2.41 5.01 2.59 5.19 2.71 5.4 2.75 5.61 2.71 5.79 2.59 5.91 2.41 5.95 2.2 5.91 1.99 5.79 1.81 5.61 1.69 5.4 1.65 5.19 1.69 5.01 1.81 4.89 1.99zM4.14 4.9Q5 4.9 5.13 5.75L5.23 6.45Q5.4 7.6 4.24 7.6L3.76 7.6Q2.6 7.6 2.77 6.45L2.87 5.75Q3 4.9 3.86 4.9z' },
  leaf: { name: 'Leaf', d: 'M6.63 .2Q7.7 .15 7.65 1.22L7.58 1.85 7.44 2.59 7.25 3.27 7 3.89 6.7 4.43 6.36 4.92 5.96 5.34 5.52 5.7 5.04 5.99 4.51 6.23 3.95 6.41 3.34 6.53 2.69 6.59 1.93 6.59Q1.77 6.58 1.66 6.69L1.13 7.22Q.5 7.85 .25 7.6Q0 7.35 .63 6.72L1.16 6.19Q1.27 6.08 1.26 5.92L1.26 5.16 1.32 4.51 1.44 3.9 1.62 3.34 1.86 2.81 2.15 2.33 2.51 1.89 2.93 1.49 3.42 1.15 3.96 .85 4.58 .6 5.26 .41zM5.75 2Q5.6 1.85 5.45 2L2.64 4.9Q2.5 5.05 2.65 5.2L2.75 5.3Q2.9 5.45 3.05 5.3L5.86 2.4Q6 2.25 5.85 2.1z' },
  eye: { name: 'Eye', d: 'M.56 4.65Q0 4 .56 3.35L1 2.91 1.5 2.48 2 2.12 2.5 1.85 3 1.66 3.5 1.54 4 1.5 4.5 1.54 5 1.66 5.5 1.85 6 2.12 6.5 2.48 7.44 3.35Q8 4 7.44 4.65L6.5 5.52 6 5.88 5.5 6.15 5 6.34 4.5 6.46 4 6.5 3.5 6.46 3 6.34 2.5 6.15 2 5.88 1.5 5.52zM5.76 4.73 5.86 4.37 5.9 4 5.86 3.63 5.76 3.27 5.58 2.94 5.34 2.66 5.06 2.42 4.73 2.24 4.37 2.14 4 2.1 3.63 2.14 3.27 2.24 2.94 2.42 2.66 2.66 2.42 2.94 2.24 3.27 2.14 3.63 2.1 4 2.14 4.37 2.24 4.73 2.42 5.06 2.66 5.34 2.94 5.58 3.27 5.76 3.63 5.86 4 5.9 4.37 5.86 4.73 5.76 5.06 5.58 5.34 5.34 5.58 5.06zM5.03 3.8 5.03 4.2 4.87 4.58 4.58 4.87 4.2 5.03 3.8 5.03 3.42 4.87 3.13 4.58 2.97 4.2 2.97 3.8 3.13 3.42 3.42 3.13 3.8 2.97 4.2 2.97 4.58 3.13 4.87 3.42z' },
} satisfies Record<string, { name: string; d: string }>
export type Shape = keyof typeof shapes

/** Sets the chosen colours and shapes. Called with every status poll. */
export function setModelMarks(next: Record<string, Mark>) {
  if (JSON.stringify(next) !== JSON.stringify(marks)) marks = next
}

/** A model's shape. Circle unless one was chosen. */
export function modelShape(model: string): Shape {
  const p = peerModel(model)
  const s = p ? p.view.shape(p.model) : marks[modelId(model)]?.shape
  return s && s in shapes ? s : 'circle'
}

/** The palette index the server gave a model, if any. */
export const paletteIndex = (model: string): number | undefined => stored[modelId(model)]

/** A model's colour outside the palette, if one was chosen. */
export const customColor = (model: string) => marks[modelId(model)]?.color

/**
 * Changes for every change to any colour or shape. Charts read it with `void`
 * so they are rebuilt with the new look.
 */
export const marksKey = () => JSON.stringify(stored) + JSON.stringify(marks) + peerMarksKey()

/**
 * Saves a model's colour and shape on the server. `palette` picks a palette
 * colour and drops an own colour; `color` is an own colour.
 */
export async function saveMark(model: string, change: { palette?: number; color?: string; shape: Shape }) {
  model = modelId(model)
  const res = await fetch(`/notus/api/models/${encodeURIComponent(model)}/mark`, {
    method: 'PUT',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ palette: change.palette, color: change.color ?? '', shape: change.shape }),
  })
  if (!res.ok) throw new Error((await res.text()).trim() || `HTTP ${res.status}`)
  // Show it at once rather than at the next status poll.
  if (change.palette !== undefined) stored = { ...stored, [model]: change.palette }
  const m: Mark = {}
  if (change.color && change.palette === undefined) m.color = change.color
  if (change.shape !== 'circle') m.shape = change.shape
  const next = { ...marks }
  if (m.color || m.shape) next[model] = m
  else delete next[model]
  marks = next
}

/** Sets the stored colours. Called with every status poll. */
export function setModelColors(colors: Record<string, number>) {
  const keys = Object.keys(colors)
  if (keys.length === Object.keys(stored).length && keys.every((k) => stored[k] === colors[k])) return
  stored = colors
}

/** A model ID's own colour, or else the palette colour the server gave it. */
function ownOrStored(id: string) {
  const own = marks[id]?.color
  if (own) return own
  const i = stored[id]
  return i !== undefined ? palette[i % palette.length] : undefined
}

export function modelColor(model: string) {
  // Another server's model (peerModels.ts) has the colour it has there.
  const p = peerModel(model)
  if (p) model = p.model
  const color = p ? p.view.color(model) : ownOrStored((model = modelId(model)))
  if (color) return color
  let h = 0
  for (const c of model) h = (h * 31 + c.charCodeAt(0)) >>> 0
  return palette[h % autoColors]
}
