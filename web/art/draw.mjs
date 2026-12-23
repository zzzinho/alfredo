// husky.txt 의 도트를 화면과 문서가 쓰는 그림 파일로 옮긴다. node web/art/draw.mjs
import fs from 'node:fs';
import zlib from 'node:zlib';

const source = fs.readFileSync(new URL('husky.txt', import.meta.url), 'utf8');
const out = (path, data) => fs.writeFileSync(new URL(`../../${path}`, import.meta.url), data);

const PALETTE = Object.fromEntries([...source.matchAll(/^(\w) = (#\w{6})/gm)].map((m) => m.slice(1)));
const layers = [...source.matchAll(/^\[([\w-]+) (\d+) (\d+)\]\n((?:[.\w]+\n)+)/gm)]
  .map(([, name, x, y, rows]) => ({ name, x: Number(x), y: Number(y), rows: rows.trim().split('\n') }));
const named = (name) => layers.filter((layer) => layer.name === name);

const canvas = (width, height, dot = '.') => Array.from({ length: height }, () => Array(width).fill(dot));
function stamp(grid, { rows, x, y }, { dx = 0, dy = 0, behind = false } = {}) {
  rows.forEach((row, j) => [...row].forEach((dot, i) => {
    if (dot === '.' || (behind && grid[y + dy + j][x + dx + i] !== '.')) return;
    grid[y + dy + j][x + dx + i] = dot;
  }));
  return grid;
}

function sitting({ shut = false, tail = 0 } = {}) {
  const grid = stamp(canvas(12, 12), named('body')[0]);
  stamp(grid, named('tail')[0], { dy: tail, behind: true });
  if (shut) named('eye-shut').forEach((eye) => stamp(grid, eye));
  return grid;
}

// 같은 색이 이어진 칸을 직사각형 하나로 묶는다. 칸마다 그리면 확대할 때 이음매가 보인다.
function paths(grid) {
  const byColor = {};
  const left = grid.map((row) => [...row]);
  left.forEach((row, y) => row.forEach((dot, x) => {
    if (left[y][x] === '.') return;
    let w = 1;
    while (left[y][x + w] === dot) w++;
    let h = 1;
    while (left[y + h]?.slice(x, x + w).every((d) => d === dot)) h++;
    for (let j = 0; j < h; j++) left[y + j].fill('.', x, x + w);
    (byColor[dot] ??= []).push(`M${x} ${y}h${w}v${h}h-${w}z`);
  }));
  return Object.entries(byColor).map(([dot, d]) => `<path fill="${PALETTE[dot]}" d="${d.join('')}"/>`).join('\n');
}

function svg(grid, { scale = 1, background } = {}) {
  const [w, h] = [grid[0].length, grid.length];
  const back = background ? `<path fill="${background}" d="M0 0h${w}v${h}H0z"/>\n` : '';
  return `<svg xmlns="http://www.w3.org/2000/svg" width="${w * scale}" height="${h * scale}" viewBox="0 0 ${w} ${h}" shape-rendering="crispEdges">\n${back}${paths(grid)}\n</svg>\n`;
}

const rgb = (hex) => [1, 3, 5].map((i) => parseInt(hex.slice(i, i + 2), 16));
function chunk(type, data) {
  const body = Buffer.concat([Buffer.from(type), data]);
  const size = Buffer.alloc(4);
  size.writeUInt32BE(data.length);
  const crc = Buffer.alloc(4);
  crc.writeUInt32BE(zlib.crc32(body));
  return Buffer.concat([size, body, crc]);
}
// 한 변이 size 인 불투명한 PNG 한가운데에 그림을 dot 배로 놓는다.
function png(grid, { size, dot, background }) {
  const [x0, y0] = [grid[0].length, grid.length].map((n) => Math.floor((size - n * dot) / 2));
  const line = (y) => Buffer.from([0, ...Array.from({ length: size }, (_, x) => {
    const at = grid[Math.floor((y - y0) / dot)]?.[Math.floor((x - x0) / dot)] ?? '.';
    return rgb(at === '.' ? background : PALETTE[at]);
  }).flat()]);
  const header = Buffer.alloc(13);
  header.writeUInt32BE(size, 0);
  header.writeUInt32BE(size, 4);
  header.set([8, 2, 0, 0, 0], 8);
  return Buffer.concat([Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]), chunk('IHDR', header),
    chunk('IDAT', zlib.deflateSync(Buffer.concat(Array.from({ length: size }, (_, y) => line(y))), { level: 9 })),
    chunk('IEND', Buffer.alloc(0))]);
}

const APP_BACKGROUND = '#11151a';
const face = named('body')[0].rows.slice(0, 9);
const tile = stamp(canvas(12, 12), { rows: face, x: 1, y: 1 });

const FRAMES = [sitting(), sitting({ shut: true }), sitting({ tail: -1 })];
out('web/static/husky.svg', svg(FRAMES[0].map((_, y) => FRAMES.flatMap((frame) => frame[y]))));
out('docs/images/alfredo.svg', svg(FRAMES[0], { scale: 10 }));

out('web/static/favicon.svg', svg(tile, { scale: 4 }));
out('web/static/icon.svg', svg(tile, { scale: 40, background: APP_BACKGROUND }));
out('web/static/icon-512.png', png(face, { size: 512, dot: 40, background: APP_BACKGROUND }));
// 가장자리 20%가 잘려도 얼굴이 남는 크기
out('web/static/icon-maskable-512.png', png(face, { size: 512, dot: 30, background: APP_BACKGROUND }));
out('web/static/apple-touch-icon.png', png(face, { size: 180, dot: 14, background: APP_BACKGROUND }));
