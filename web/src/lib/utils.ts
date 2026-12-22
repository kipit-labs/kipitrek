export { cn } from "cn"

/** The track files the server imports, for a file input. */
export const trackTypes = '.gpx,.fit,application/gpx+xml,application/vnd.ant.fit'
export const isTrackFile = (f: File) => /\.(gpx|fit)$/i.test(f.name)
