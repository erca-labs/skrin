/** Where a finger presses, in percent of the screen. */
export type Press = readonly [x: number, y: number];

export function Finger({ at }: { at: Press }) {
    return <span className="finger" style={{ left: `${at[0]}%`, top: `${at[1]}%` }} aria-hidden="true" />;
}
