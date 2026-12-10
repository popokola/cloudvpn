import {useEffect, useMemo, useRef, useState} from 'react';
import {Badge, Button, Card} from './ui';
import land from './cosmos-land.json';
import {providerNames} from './pages';
import {vpnStatus} from './vpn-status';

const coordinates = {
  atl: [33.75, -84.39], ord: [41.88, -87.63], ewr: [40.71, -74.01],
  sea: [47.61, -122.33], ams: [52.37, 4.9], lhr: [51.51, -0.13],
  mxp: [45.46, 9.19], nrt: [35.68, 139.69], syd: [-33.87, 151.21],
  fsn1: [50.48, 12.37], hel1: [60.17, 24.94], ash: [39.04, -77.49],
  par: [48.86, 2.35]
};
const radians = Math.PI / 180;
const range = (start, end, step) => Array.from({length: Math.floor((end - start) / step) + 1}, (_, index) => start + index * step);
const clamp = (value, min, max) => Math.min(max, Math.max(min, value));

function sphere(latitude, longitude) {
  const phi = latitude * radians;
  const theta = longitude * radians;
  return [Math.cos(phi) * Math.sin(theta), Math.sin(phi), Math.cos(phi) * Math.cos(theta)];
}

const mesh = [
  ...range(-75, 75, 15).map(lat => range(-180, 180, 3).map(lon => sphere(lat, lon))),
  ...range(-180, 165, 15).map(lon => range(-90, 90, 3).map(lat => sphere(lat, lon)))
];
const landPoints = land.rows.flatMap(([lat, ...longitudes]) => longitudes.map(lon => sphere(lat, lon)));

function getMarkers(sessions, locations) {
  const groups = new Map();
  for (const session of sessions) {
    if (['create-rejected', 'deleting'].includes(session.status)) continue;
    const location = locations.find(item => item.Provider === session.provider && item.Name === session.destination);
    const id = location?.ID || (session.provider === 'vultr' && session.destination === 'Paris' ? 'par' : '');
    if (!coordinates[id]) continue;
    const marker = groups.get(id) || {id, city: session.destination, provider: session.provider, sessions: []};
    marker.sessions.push(session);
    groups.set(id, marker);
  }
  return [...groups.values()].map(marker => {
    const [lat, lon] = coordinates[marker.id];
    return {...marker, lat, lon, position: sphere(lat, lon)};
  });
}

function drawGlobe(canvas, view, markers, selected, twinkle = false) {
  const context = canvas.getContext('2d');
  if (!context) return [];
  const {clientWidth: width, clientHeight: height} = canvas;
  if (!width || !height) return [];
  const scale = Math.min(window.devicePixelRatio || 1, 2);
  if (canvas.width !== Math.round(width * scale) || canvas.height !== Math.round(height * scale)) {
    canvas.width = Math.round(width * scale);
    canvas.height = Math.round(height * scale);
  }
  context.setTransform(scale, 0, 0, scale, 0, 0);
  context.clearRect(0, 0, width, height);

  const dark = document.documentElement.dataset.theme === 'dark';
  const cx = width / 2;
  const cy = height / 2;
  const radius = Math.min(width, height) * 0.39 * view.zoom;
  const sinLon = Math.sin(view.lon * radians);
  const cosLon = Math.cos(view.lon * radians);
  const sinLat = Math.sin(view.lat * radians);
  const cosLat = Math.cos(view.lat * radians);

  function project([x, y, z]) {
    const depth = z * cosLon + x * sinLon;
    return {
      x: cx + radius * (x * cosLon - z * sinLon),
      y: cy - radius * (y * cosLat - depth * sinLat),
      depth: depth * cosLat + y * sinLat
    };
  }

  const ocean = context.createRadialGradient(cx - radius * .25, cy - radius * .25, 0, cx, cy, radius * 1.15);
  ocean.addColorStop(0, dark ? '#262627' : '#fafafa');
  ocean.addColorStop(1, dark ? '#171718' : '#f0f0f0');
  context.beginPath();
  context.arc(cx, cy, radius, 0, Math.PI * 2);
  context.fillStyle = ocean;
  context.fill();
  context.strokeStyle = dark ? '#77777a' : '#b1b1b4';
  context.lineWidth = 1;
  context.stroke();

  context.beginPath();
  for (const line of mesh) {
    let connected = false;
    for (const point of line) {
      const current = project(point);
      if (current.depth < 0) {
        connected = false;
      } else if (connected) {
        context.lineTo(current.x, current.y);
      } else {
        context.moveTo(current.x, current.y);
        connected = true;
      }
    }
  }
  context.strokeStyle = dark ? 'rgba(190, 190, 190, .27)' : 'rgba(55, 55, 60, .15)';
  context.stroke();

  const animationTime = twinkle ? performance.now() : 0;
  const phase = animationTime / 740;
  context.fillStyle = dark ? '#dedee0' : '#35353a';
  for (let group = 0; group < 3; group++) {
    context.globalAlpha = (dark ? .56 : .54) + (dark ? .09 : .06) * Math.sin(phase + group * 2.094);
    for (let index = group; index < landPoints.length; index += 3) {
      const current = project(landPoints[index]);
      if (current.depth > .015) {
        const size = dark ? 1 + current.depth * .65 : .55 + current.depth * .95;
        context.fillRect(current.x - size / 2, current.y - size / 2, size, size);
      }
    }
  }
  context.globalAlpha = 1;

  return markers.flatMap(marker => {
    const current = project(marker.position);
    if (current.depth < 0) return [];
    const active = marker.id === selected;
    const pulse = twinkle ? (1 - Math.cos(animationTime / 270 + marker.lon * radians)) / 2 : 0;
    context.beginPath();
    context.arc(current.x, current.y, (active ? 12 : 9) + pulse * 8, 0, Math.PI * 2);
    context.fillStyle = dark ? '#3fe397' : '#209963';
    context.globalAlpha = .23 - pulse * .16;
    context.fill();
    context.globalAlpha = 1;
    context.beginPath();
    context.arc(current.x, current.y, active ? 5 : 4, 0, Math.PI * 2);
    context.fillStyle = dark ? '#68ffae' : '#168254';
    context.shadowColor = '#68ffae';
    context.shadowBlur = 12;
    context.fill();
    context.shadowBlur = 0;
    return [{...current, marker}];
  });
}

export default function Cosmos({sessions, locations, onDetails}) {
  const markers = useMemo(() => getMarkers(sessions, locations), [sessions, locations]);
  const [selectedId, setSelectedId] = useState(markers[0]?.id);
  const [openedId, setOpenedId] = useState(null);
  const opened = markers.find(marker => marker.id === openedId);
  const selected = markers.find(marker => marker.id === selectedId) || markers[0];
  const canvas = useRef(null);
  const centered = useRef(Boolean(selected));
  const view = useRef({lat: selected?.lat ?? 24, lon: selected?.lon ?? 4, zoom: 1});
  const pointers = useRef(new Map());
  const dragged = useRef(false);
  const render = useRef(() => {});

  useEffect(() => {
    const element = canvas.current;
    if (!centered.current && selected) {
      Object.assign(view.current, {lat: selected.lat, lon: selected.lon});
      centered.current = true;
    }
    let frame;
    let timer;
    const reduceMotion = matchMedia('(prefers-reduced-motion: reduce)');
    function updateAnimation() {
      clearInterval(timer);
      if (!reduceMotion.matches) timer = setInterval(schedule, markers.length ? 50 : 100);
      schedule();
    }
    function schedule() {
      if (frame !== undefined) return;
      frame = requestAnimationFrame(() => {
        frame = undefined;
        drawGlobe(element, view.current, markers, selected?.id, !reduceMotion.matches);
      });
    }
    function wheel(event) {
      event.preventDefault();
      const delta = event.deltaY * (event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? element.clientHeight : 1);
      view.current.zoom = clamp(view.current.zoom * Math.exp(-delta * .0014), .75, 1.65);
      schedule();
    }

    render.current = schedule;
    const observer = new ResizeObserver(schedule);
    observer.observe(element);
    element.addEventListener('wheel', wheel, {passive: false});
    const themeObserver = new MutationObserver(schedule);
    themeObserver.observe(document.documentElement, {attributes: true, attributeFilter: ['data-theme']});
    reduceMotion.addEventListener('change', updateAnimation);
    updateAnimation();
    return () => {
      observer.disconnect();
      themeObserver.disconnect();
      reduceMotion.removeEventListener('change', updateAnimation);
      clearInterval(timer);
      element.removeEventListener('wheel', wheel);
      cancelAnimationFrame(frame);
    };
  }, [markers, selected]);

  function focusMarker(marker) {
    setSelectedId(marker.id);
    setOpenedId(marker.id);
    Object.assign(view.current, {lat: marker.lat, lon: marker.lon});
    render.current();
  }

  function zoomBy(factor) {
    view.current.zoom = clamp(view.current.zoom * factor, .75, 1.65);
    render.current();
  }

  function moveCanvas(event) {
    const previous = pointers.current.get(event.pointerId);
    if (!previous) return;
    const point = [event.clientX, event.clientY];
    const other = [...pointers.current].find(([id]) => id !== event.pointerId)?.[1];
    pointers.current.set(event.pointerId, point);
    if (other) {
      dragged.current = true;
      const before = Math.hypot(previous[0] - other[0], previous[1] - other[1]);
      const after = Math.hypot(point[0] - other[0], point[1] - other[1]);
      if (before > 0) zoomBy(after / before);
      return;
    }
    const dx = point[0] - previous[0];
    const dy = point[1] - previous[1];
    if (!dx && !dy) return;
    dragged.current = true;
    const sensitivity = 135 / (Math.min(event.currentTarget.clientWidth, event.currentTarget.clientHeight) * view.current.zoom);
    view.current.lon -= dx * sensitivity;
    view.current.lat = clamp(view.current.lat + dy * sensitivity, -89, 89);
    render.current();
  }

  function stopPointer(event, cancelled = false) {
    if (!pointers.current.delete(event.pointerId) || cancelled || dragged.current || pointers.current.size) return;
    const element = event.currentTarget;
    const bounds = element.getBoundingClientRect();
    const points = drawGlobe(element, view.current, markers, selected?.id);
    const hit = points.find(point => Math.hypot(point.x - event.clientX + bounds.left, point.y - event.clientY + bounds.top) <= 16);
    if (hit) focusMarker(hit.marker);
  }

  return <Card className="cosmos" aria-label="Globe des VPN">
    <div className="cosmos-stage">
      <canvas ref={canvas} tabIndex={0} aria-label="Globe interactif" aria-describedby="cosmos-help"
        onPointerDown={event => {
          if (event.button !== 0 || pointers.current.size >= 2) return;
          event.preventDefault();
          if (!pointers.current.size) dragged.current = false;
          pointers.current.set(event.pointerId, [event.clientX, event.clientY]);
          event.currentTarget.setPointerCapture(event.pointerId);
        }}
        onPointerMove={moveCanvas} onPointerUp={stopPointer}
        onPointerCancel={event => stopPointer(event, true)}
        onLostPointerCapture={event => pointers.current.delete(event.pointerId)}
        onKeyDown={event => {
          const direction = {ArrowLeft: [-8, 0], ArrowRight: [8, 0], ArrowUp: [0, 8], ArrowDown: [0, -8]}[event.key];
          if (direction) {
            event.preventDefault();
            view.current.lon += direction[0];
            view.current.lat = clamp(view.current.lat + direction[1], -89, 89);
            render.current();
          }
        }}/>
      {opened && <Card className="cosmos-popup" aria-label={'VPN à ' + opened.city}>
        <div className="cosmos-popup-title">
          <h2>{opened.city}</h2>
          <Button variant="ghost" aria-label="Fermer la fiche" onClick={() => setOpenedId(null)}>×</Button>
        </div>
        {opened.sessions.map(session => {
          const [label, tone] = vpnStatus(session);
          const free = session.shared && Math.max(0, session.shared.capacity - session.shared.used);
          return <div className="cosmos-server" key={session.name}>
            <div className="cosmos-server-status">
              <strong>{providerNames[session.provider]}</strong>
              <Badge tone={tone}>{label}</Badge>
            </div>
            <p className="muted">{session.shared
              ? free + '/' + session.shared.capacity + ' places libres'
              : 'VPN individuel'}</p>
            <Button onClick={() => onDetails(session.name)}>Ouvrir les détails du VPN</Button>
          </div>;
        })}
      </Card>}
      <div className="cosmos-controls" role="group" aria-label="Zoom du globe">
        <Button onClick={() => zoomBy(1.16)} aria-label="Agrandir le globe">+</Button>
        <Button onClick={() => zoomBy(1 / 1.16)} aria-label="Réduire le globe">−</Button>
      </div>
    </div>
    <div className="cosmos-footer">
      <p className="muted" id="cosmos-help">Fais glisser le globe ou utilise les flèches. Zoome avec la molette, deux doigts ou les boutons.</p>
      {markers.length ? <div className="cosmos-locations" aria-label="Emplacements des serveurs">
        {markers.map(marker => <Button key={marker.id} aria-pressed={marker.id === selected?.id} onClick={() => focusMarker(marker)}>
          <span className="cosmos-dot" aria-hidden="true"/>{marker.city}{marker.sessions.length > 1 && ' · ' + marker.sessions.length}
        </Button>)}
      </div> : <p className="muted">Aucun emplacement à afficher.</p>}
    </div>
  </Card>;
}
