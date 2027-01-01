// Draws one graph of values over time: a line or bars, with the value under the
// pointer and a table. Texts are only ever set as text, never as HTML.
'use strict';

const HEIGHT = 180;
const EDGE = { left: 46, right: 10, top: 10, bottom: 24 };

/** Makes a part of a drawing with its attributes. */
function shape(tag, attributes, text) {
  const made = document.createElementNS('http://www.w3.org/2000/svg', tag);
  for (const [name, value] of Object.entries(attributes)) made.setAttribute(name, value);
  if (text !== undefined) made.textContent = text;
  return made;
}

/** The places of a graph: turns a time and a value into a point of the drawing. */
function scale(options, width) {
  const { from, to, low, high } = options;
  return {
    x: (time) => EDGE.left + (time - from) / (to - from) * (width - EDGE.left - EDGE.right),
    y: (value) => EDGE.top + (high - value) / (high - low) * (HEIGHT - EDGE.top - EDGE.bottom),
  };
}

/** Times with equal space between them, for the texts under a line. */
const spread = ({ from, to }, count) => Array.from({ length: count }, (_, i) => from + (to - from) * (i + 0.5) / count);

/** The times of every second, third or later bar, the last bar included. */
function underBars(points, count) {
  const each = Math.ceil(points.length / count);
  return points.filter((_, index) => (points.length - 1 - index) % each === 0).map((point) => point.time);
}

/** The lines and numbers behind the values. */
function grid(options, at, width) {
  const parts = [];
  for (const value of options.marks) {
    const y = at.y(value);
    parts.push(shape('line', { class: 'grid', x1: EDGE.left, x2: width - EDGE.right, y1: y, y2: y }),
      shape('text', { x: EDGE.left - 6, y: y + 4, 'text-anchor': 'end' }, options.short(value)));
  }
  const count = Math.max(2, Math.min(6, Math.floor(width / 110)));
  for (const time of options.isCalendar ? underBars(options.points, count) : spread(options, count)) {
    parts.push(shape('text', { x: at.x(time), y: HEIGHT - 6, 'text-anchor': 'middle' }, options.timeMark(time)));
  }
  return parts;
}

/** The line; it is broken where a value is missing. */
function linePath(points, at, step) {
  let path = '';
  let before = null;
  for (const point of points) {
    if (point.value === null) continue;
    const isNext = before !== null && point.time - before <= step * 1.5;
    // A single point gets a very short line, so that it is seen as a dot.
    path += `${isNext ? 'L' : 'M'}${at.x(point.time).toFixed(1)} ${at.y(point.value).toFixed(1)}${isNext ? '' : 'h.1'}`;
    before = point.time;
  }
  return shape('path', { class: 'line', d: path });
}

/** One bar for every point above zero. */
function bars(points, at, step) {
  const thick = Math.max(1, Math.min(24, at.x(step) - at.x(0) - 2));
  return points.filter((point) => point.value > 0).map((point) => {
    const y = at.y(point.value);
    return shape('rect', { class: 'bar', x: at.x(point.time) - thick / 2, y, width: thick, height: at.y(0) - y });
  });
}

/** Shows the value nearest to the pointer, or the next one for the arrow keys. */
function addPointer(plot, drawing, options, at, width) {
  const known = options.points.filter((point) => point.value !== null);
  const cross = shape('line', { class: 'cross', y1: EDGE.top, y2: HEIGHT - EDGE.bottom });
  const dot = shape('circle', { class: 'dot', r: 5 });
  const tip = element('div', 'tip');
  let chosen = known.length - 1;
  const show = (index) => {
    chosen = Math.max(0, Math.min(known.length - 1, index));
    const point = known[chosen];
    const { time, value } = point;
    const x = at.x(time);
    cross.setAttribute('x1', x);
    cross.setAttribute('x2', x);
    dot.setAttribute('cx', x);
    dot.setAttribute('cy', at.y(value));
    tip.replaceChildren(element('strong', '', options.full(value, point)), options.timeText(time));
    if (!tip.isConnected) {
      drawing.append(cross, dot);
      plot.append(tip);
    }
    tip.style.left = `${Math.max(0, Math.min(x + 12, width - tip.offsetWidth))}px`;
  };
  const hide = () => [cross, dot, tip].forEach((part) => part.remove());
  drawing.addEventListener('pointermove', (event) => {
    const x = event.clientX - drawing.getBoundingClientRect().left;
    const distance = (index) => Math.abs(at.x(known[index].time) - x);
    show(known.reduce((best, _, index) => (distance(index) < distance(best) ? index : best), 0));
  });
  drawing.addEventListener('pointerleave', hide);
  plot.addEventListener('focus', () => plot.matches(':focus-visible') && show(chosen));
  plot.addEventListener('blur', hide);
  plot.addEventListener('keydown', (event) => {
    const move = { ArrowLeft: -1, ArrowRight: 1 }[event.key];
    if (!move) return;
    event.preventDefault();
    show(chosen + move);
  });
}

/**
 * Draws a graph into `plot`, as wide as this element is now.
 *
 * options: points [{time, value}] with null for "not known", step (seconds
 * between two points), from and to (times), low and high (values), marks
 * (values with a line), isBars, isCalendar (a text stands under its bar),
 * title, and the texts short(value), full(value, point), timeMark(time) and
 * timeText(time).
 */
function drawChart(plot, options) {
  const width = Math.max(200, plot.clientWidth);
  const at = scale(options, width);
  const drawing = shape('svg', { class: 'chart', viewBox: `0 0 ${width} ${HEIGHT}`, role: 'img', 'aria-label': options.title });
  drawing.append(...grid(options, at, width));
  if (options.isBars) drawing.append(...bars(options.points, at, options.step));
  else drawing.append(linePath(options.points, at, options.step));
  plot.tabIndex = 0;
  plot.replaceChildren(drawing);
  if (options.points.some((point) => point.value !== null)) addPointer(plot, drawing, options, at, width);
}
