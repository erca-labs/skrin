import {
    CalendarDays,
    ChartGantt,
    Contact,
    Kanban,
    type LucideIcon,
    Mail,
    MessageCircle,
    Presentation,
    Sheet,
    SquarePen,
    Video,
} from 'lucide-react';
import type { Body } from 'matter-js';
import { type CSSProperties, useEffect, useRef } from 'react';

/** What Skrin will never have. */
const things: readonly [name: string, icon: LucideIcon][] = [
    ['Calendar', CalendarDays],
    ['Chat', MessageCircle],
    ['Slides', Presentation],
    ['Spreadsheets', Sheet],
    ['Video calls', Video],
    ['Whiteboard', SquarePen],
    ['Tasks', Kanban],
    ['Mail', Mail],
    ['Contacts', Contact],
    ['Timesheets', ChartGantt],
];

/** Where they lie before they move, or for people who want less motion: [left in percent, tilt in degrees]. */
const resting: readonly [left: number, tilt: number][] = [
    [9, -11],
    [27, -5],
    [47, 2],
    [66, 5],
    [84, 12],
];

/** The height of the lid's curve, the same as --lid in site.css. */
const lidHeight = (width: number) => (width > 640 ? 110 : 56);

/** The parts of an office suite rain down on the closed lid, and slide off it. */
export function Rain() {
    const area = useRef<HTMLDivElement>(null);

    useEffect(() => {
        const box = area.current;
        if (!box || window.matchMedia('(prefers-reduced-motion: reduce)').matches) {
            return;
        }

        let stop: (() => void) | undefined;
        let gone = false;
        const near = new IntersectionObserver(
            ([entry]) => {
                if (entry.isIntersecting) {
                    near.disconnect();
                    void import('matter-js').then((matter) => {
                        if (!gone) {
                            stop = start(matter.default ?? matter, box);
                        }
                    });
                }
            },
            { rootMargin: '200px' },
        );
        near.observe(box);

        return () => {
            gone = true;
            near.disconnect();
            stop?.();
        };
    }, []);

    return (
        <div className="rain" ref={area} aria-hidden="true">
            {things.map(([name, Icon], index) => (
                <span
                    key={name}
                    className={index < resting.length ? 'thing' : 'thing waiting'}
                    style={
                        index < resting.length
                            ? ({
                                  '--left': resting[index][0] / 100,
                                  '--tilt': `${resting[index][1]}deg`,
                              } as CSSProperties)
                            : undefined
                    }
                >
                    <Icon />
                    {name}
                </span>
            ))}
        </div>
    );
}

function start({ Bodies, Body, Composite, Engine, Vertices }: typeof import('matter-js'), box: HTMLElement) {
    // First, as some of them have no size until they move.
    box.classList.add('moving');
    const engine = Engine.create({ gravity: { x: 0, y: 0.9 } });
    const elements = [...box.querySelectorAll<HTMLElement>('.thing')];
    const sizes = elements.map((element) => [element.offsetWidth, element.offsetHeight] as const);
    const queue = elements.map((_, index) => index);
    const falling = new Map<number, Body>();
    let lid: Body | undefined;
    let width = 0;

    function build() {
        width = box.clientWidth;
        const height = lidHeight(width);
        const top = box.clientHeight - height;
        // Half an ellipse, a little wider than the page, so that things slide all the way off.
        const curve = Array.from({ length: 61 }, (_, i) => {
            const angle = Math.PI - (i / 60) * Math.PI;

            return { x: width / 2 + (Math.cos(angle) * width) / 2, y: top + height - Math.sin(angle) * height };
        });
        curve.push({ x: width, y: top + height + 200 }, { x: 0, y: top + height + 200 });
        const centre = Vertices.centre(curve);
        if (lid) {
            Composite.remove(engine.world, lid);
        }
        lid = Bodies.fromVertices(centre.x, centre.y, [curve], { isStatic: true, friction: 0.02, restitution: 0.4 });
        Composite.add(engine.world, lid);
    }

    function drop() {
        const index = queue.shift();
        if (index === undefined) {
            return;
        }

        const [w, h] = sizes[index];
        // On a wide page they come down on either side of the words, not in front of them.
        const side = Math.random() < 0.5 ? -1 : 1;
        const from = width > 1000 ? 0.5 + side * (0.24 + Math.random() * 0.16) : 0.2 + Math.random() * 0.6;
        const body = Bodies.rectangle(width * from, -h, w, h, {
            angle: (Math.random() - 0.5) * 0.9,
            chamfer: { radius: h / 2 - 1 },
            friction: 0.02,
            frictionAir: 0.012,
            restitution: 0.45,
        });
        Body.setVelocity(body, { x: width > 1000 ? -side * Math.random() * 3.5 : 0, y: 0 });
        Body.setAngularVelocity(body, (Math.random() - 0.5) * 0.05);
        falling.set(index, body);
        Composite.add(engine.world, body);
    }

    function draw() {
        for (const [index, body] of falling) {
            const [w, h] = sizes[index];
            const { x, y } = body.position;
            if (x < -w || x > width + w || y > box.clientHeight + w) {
                Composite.remove(engine.world, body);
                falling.delete(index);
                queue.push(index);
                elements[index].style.visibility = 'hidden';
                continue;
            }
            // Nothing stays on the lid for ever, not even in the middle.
            if (y > 0) {
                Body.applyForce(body, body.position, { x: Math.sign(x - width / 2 || 1) * body.mass * 0.00009, y: 0 });
            }
            elements[index].style.visibility = 'visible';
            elements[index].style.transform = `translate(${x - w / 2}px, ${y - h / 2}px) rotate(${body.angle}rad)`;
        }
    }

    const step = 1000 / 60;
    let frame = 0;
    let before = 0;
    let left = 0;
    let untilNext = 0;

    function tick(now: number) {
        frame = requestAnimationFrame(tick);
        left += Math.min(now - before, 100);
        before = now;
        while (left >= step) {
            left -= step;
            untilNext -= step;
            if (untilNext <= 0 && falling.size < (width > 640 ? 8 : 5)) {
                drop();
                untilNext = 850;
            }
            Engine.update(engine, step);
        }
        draw();
    }

    /** A thing that is touched is thrown away. */
    function toss(event: PointerEvent) {
        const index = elements.indexOf((event.target as Element).closest<HTMLElement>('.thing')!);
        const body = falling.get(index);
        if (body) {
            const side = Math.sign(body.position.x - event.clientX + box.getBoundingClientRect().left) || 1;
            Body.setVelocity(body, { x: side * (3 + Math.random() * 4), y: -11 });
            Body.setAngularVelocity(body, side * 0.12);
        }
    }

    const visible = new IntersectionObserver(([entry]) => {
        cancelAnimationFrame(frame);
        if (entry.isIntersecting) {
            before = performance.now();
            frame = requestAnimationFrame(tick);
        }
    });
    const resized = new ResizeObserver(() => {
        if (box.clientWidth !== width) {
            build();
        }
    });

    build();
    visible.observe(box);
    resized.observe(box);
    box.addEventListener('pointerdown', toss);
    box.addEventListener('pointerover', toss);

    return () => {
        cancelAnimationFrame(frame);
        visible.disconnect();
        resized.disconnect();
        box.removeEventListener('pointerdown', toss);
        box.removeEventListener('pointerover', toss);
        box.classList.remove('moving');
        for (const element of elements) {
            element.style.removeProperty('transform');
            element.style.removeProperty('visibility');
        }
        Engine.clear(engine);
    };
}
