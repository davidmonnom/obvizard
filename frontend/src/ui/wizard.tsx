/**
 * The pixel wizard, drawn inline so its hat follows the accent colour: the hat (--hat) and its brim
 * (--hat-edge), with a lit edge and a shaded side mixed from them, so the relief works with every
 * palette. The light comes from the top left. The face, beard, outline and stars never change.
 * The macOS app icon (build/appicon.*) keeps the violet hat. Shown at whole multiples of its 16px
 * grid only.
 */
const pixels: readonly (readonly [fill: string, runs: string])[] = [
    // outline
    [
        "#1B1230",
        "9,0,1 12,0,1 8,1,1 11,1,1 7,2,1 11,2,1 6,3,1 11,3,1 6,4,1 11,4,1 5,5,1 11,5,1 2,6,3 12,6,2 1,7,1 14,7,1 2,8,2 12,8,2 3,9,1 6,9,1 9,9,1 12,9,1 2,10,1 13,10,1 3,11,1 12,11,1 3,12,1 12,12,1 4,13,1 11,13,1 5,14,1 10,14,1 6,15,4",
    ],
    // hat
    ["var(--hat)", "11,0,1 10,1,1 9,2,2 9,3,1 8,4,2 7,5,3 6,6,5"],
    // hat, lit edge
    ["color-mix(in srgb, var(--hat) 55%, #FFFFFF)", "10,0,1 9,1,1 8,2,1 7,3,1 7,4,1 6,5,1 5,6,1"],
    // hat, shaded side
    ["color-mix(in srgb, var(--hat) 72%, #000000)", "10,3,1 10,4,1 10,5,1 11,6,1"],
    // stars
    ["#FFD66B", "14,2,1 8,3,1 1,4,1"],
    // brim
    ["var(--hat-edge)", "3,7,9"],
    // brim, lit end
    ["color-mix(in srgb, var(--hat-edge) 65%, #FFFFFF)", "2,7,1"],
    // brim, shade
    ["color-mix(in srgb, var(--hat-edge) 80%, #000000)", "12,7,1"],
    // brim, deepest shade
    ["color-mix(in srgb, var(--hat-edge) 65%, #000000)", "13,7,1"],
    // face
    ["#FFD9B8", "4,9,2 7,9,2 10,9,2"],
    // face, under the brim
    ["#EDB892", "4,8,1 7,8,2 10,8,2"],
    // eyes and lit beard
    ["#FFFFFF", "6,8,1 9,8,1 3,10,1 4,11,1"],
    // eye, catch-light
    ["#E6EEFF", "5,8,1"],
    // beard
    ["#F6F2FF", "4,10,4 9,10,3 5,11,6 4,12,7 5,13,5 6,14,3"],
    // beard, shaded side
    ["#D6CDEB", "12,10,1 11,11,1 11,12,1 10,13,1 9,14,1"],
    // nose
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

/** The outline's side is near black, every other colour's side is that colour darkened. */
const outline = "#1B1230";
const sideOf = (fill: string) =>
    fill === outline ? "#05040A" : `color-mix(in srgb, ${fill} 70%, #000000)`;

// Each run of pixels extruded down and to the right by half a pixel of the grid, drawn as one
// solid shape so no seam shows between the steps. Rows go top to bottom so lower sides overlap.
// Like the app icon, no stars around the wizard: only the one on the hat stays.
const iconPixels = pixels.map(([fill, runs]) =>
    fill === "#FFD66B" ? ([fill, "8,3,1"] as const) : ([fill, runs] as const)
);

const sides = iconPixels
    .flatMap(([fill, runs]) =>
        runs.split(" ").map((run) => {
            const [x = 0, y = 0, width = 0] = run.split(",").map(Number);
            return { x, y, width, fill: sideOf(fill) };
        })
    )
    .sort((a, b) => a.y - b.y || a.x - b.x);

/**
 * The app icon in the sidebar: the voxel wizard on its tile, light in light mode and slate in dark,
 * from the tile colours in sidebar.css. The hat follows the accent, like the wizard. 40px, so
 * each pixel of the wizard is 2px.
 */
export function AppIcon({ className }: { className?: string }) {
    return (
        <svg className={className} width={40} height={40} viewBox="0 0 20 20" aria-hidden="true">
            <defs>
                <linearGradient id="app-icon-tile" x1="0" y1="0" x2="0.3" y2="1">
                    <stop offset="0" style={{ stopColor: "var(--tile-top)" }} />
                    <stop offset="0.6" style={{ stopColor: "var(--tile-middle)" }} />
                    <stop offset="1" style={{ stopColor: "var(--tile-bottom)" }} />
                </linearGradient>
            </defs>
            <rect
                x="0.125"
                y="0.125"
                width="19.75"
                height="19.75"
                rx="4.5"
                fill="url(#app-icon-tile)"
                style={{ stroke: "var(--tile-edge)" }}
                strokeWidth="0.25"
            />
            <g transform="translate(2 1.5)">
                {sides.map(({ x, y, width, fill }) => (
                    <path
                        key={`${x},${y}`}
                        d={`M${x} ${y}h${width}l.5 .5v1h-${width}l-.5-.5z`}
                        style={{ fill }}
                    />
                ))}
                {iconPixels.flatMap(([fill, runs]) =>
                    runs.split(" ").map((run) => {
                        const [x, y, width] = run.split(",").map(Number);
                        return (
                            <rect
                                key={run}
                                x={x}
                                y={y}
                                width={width}
                                height={1}
                                shapeRendering="crispEdges"
                                style={{ fill }}
                            />
                        );
                    })
                )}
            </g>
        </svg>
    );
}
