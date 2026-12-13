/**
 * The pixel wizard, drawn inline so its hat follows the accent colour: only the hat (--hat) and
 * its brim (--hat-edge) change; the face, beard, outline and stars never do. The macOS app icon
 * keeps its own violet copy (build/appicon.*). Shown at whole multiples of its 16px grid only.
 */
const pixels: readonly (readonly [fill: string, runs: string])[] = [
    [
        "#1B1230",
        "9,0,1 12,0,1 8,1,1 11,1,1 7,2,1 11,2,1 6,3,1 11,3,1 6,4,1 11,4,1 5,5,1 11,5,1 2,6,3 12,6,2 1,7,1 14,7,1 2,8,2 12,8,2 3,9,1 6,9,1 9,9,1 12,9,1 2,10,1 13,10,1 3,11,1 12,11,1 3,12,1 12,12,1 4,13,1 11,13,1 5,14,1 10,14,1 6,15,4",
    ],
    ["var(--hat)", "10,0,2 9,1,2 8,2,3 7,3,1 9,3,2 7,4,4 6,5,5 5,6,7"],
    ["#FFD66B", "14,2,1 8,3,1 1,4,1"],
    ["var(--hat-edge)", "2,7,12"],
    ["#FFD9B8", "4,8,1 7,8,2 10,8,2 4,9,2 7,9,2 10,9,2"],
    ["#FFFFFF", "5,8,2 9,8,1"],
    ["#F6F2FF", "3,10,5 9,10,4 4,11,8 4,12,8 5,13,6 6,14,4"],
    ["#F2A285", "8,10,1"],
];

export function Wizard({ size, className }: { size: 32 | 48; className?: string }) {
    return (
        <svg
            className={className}
            width={size}
            height={size}
            viewBox="0 0 16 16"
            shapeRendering="crispEdges"
            aria-hidden="true"
        >
            {pixels.flatMap(([fill, runs]) =>
                runs.split(" ").map((run) => {
                    const [x, y, width] = run.split(",").map(Number);
                    return <rect key={run} x={x} y={y} width={width} height={1} style={{ fill }} />;
                })
            )}
        </svg>
    );
}
