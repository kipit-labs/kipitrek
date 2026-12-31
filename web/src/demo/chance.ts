/** Always the same number from 0 to 1 for the same n. */
export const chance = (n: number) => Math.abs(Math.sin(n * 12.9898) * 43758.5453) % 1
