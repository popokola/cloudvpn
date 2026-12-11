import {useEffect, useMemo, useRef, useState} from 'react';
import {Badge, Button, Card} from './ui';
import land from './cosmos-land.json';
import {providerNames} from './pages';
import {vpnStatus} from './vpn-status';

const cityCoordinates = new Map(Object.entries({
  amsterdam: [52.37, 4.9], ashburn: [39.04, -77.49], atlanta: [33.75, -84.39],
  chennai: [13.08, 80.27], chicago: [41.88, -87.63], dallas: [32.78, -96.8],
  falkenstein: [50.48, 12.37], frankfurt: [50.11, 8.68], fremont: [37.55, -121.99],
  helsinki: [60.17, 24.94], jakarta: [-6.21, 106.85],
  london: [51.51, -0.13], londres: [51.51, -0.13], 'los angeles': [34.05, -118.24],
  madrid: [40.42, -3.7], melbourne: [-37.81, 144.96], miami: [25.76, -80.19],
  milan: [45.46, 9.19], mumbai: [19.08, 72.88], 'new york': [40.71, -74.01],
  newark: [40.74, -74.17], osaka: [34.69, 135.5], paris: [48.86, 2.35],
  'sao paulo': [-23.55, -46.63], seattle: [47.61, -122.33], singapore: [1.35, 103.82],
  stockholm: [59.33, 18.07], sydney: [-33.87, 151.21], tokyo: [35.68, 139.69],
  toronto: [43.65, -79.38], washington: [38.95, -77.45]
}));
const radians = Math.PI / 180;
const range = (start, end, step) => Array.from({length: Math.floor((end - start) / step) + 1}, (_, index) => start + index * step);
const clamp = (value, min, max) => Math.min(max, Math.max(min, value));

function sphere(latitude, longitude) {
  const phi = latitude * radians;
  const theta = longitude * radians;
  return [Math.cos(phi) * Math.sin(theta), Math.sin(phi), Math.cos(phi) * Math.cos(theta)];
}

const globeMesh = [
  ...range(-75, 75, 15).map(lat => range(-180, 180, 3).map(lon => sphere(lat, lon))),
  ...range(-180, 165, 15).map(lon => range(-90, 90, 3).map(lat => sphere(lat, lon)))
];
const landPoints = land.rows.flatMap(([lat, ...longitudes]) => longitudes.map(lon => [lat, lon]));
const globePoints = landPoints.map(([lat, lon]) => sphere(lat, lon));
const mobileQuery = '(max-width: 640px)';

function mapLayout(canvas, view) {
  const {clientWidth: width, clientHeight: height} = canvas;
  const unit = Math.max(0, Math.min(width - 24, (height - 24) * 2)) / 360 * view.zoom;
  const lonLimit = unit ? Math.max(0, 180 - width / (2 * unit)) : 0;
  const latLimit = unit ? Math.max(0, 90 - height / (2 * unit)) : 0;
  const lon = clamp(view.lon, -lonLimit, lonLimit);
  const lat = clamp(view.lat, -latLimit, latLimit);
  return {unit, lon, lat, cx: width / 2 - lon * unit, cy: height / 2 + lat * unit};
}

function panMap(canvas, view, dx, dy) {
  const {unit, lon, lat} = mapLayout(canvas, view);
  if (!unit) return;
  const next = mapLayout(canvas, {...view, lon: lon - dx / unit, lat: lat + dy / unit});
  Object.assign(view, {lon: next.lon, lat: next.lat});
}

function zoomMap(canvas, view, factor) {
  const {lon, lat} = mapLayout(canvas, view);
  view.zoom = clamp(view.zoom * factor, 1, 4);
  const next = mapLayout(canvas, {...view, lon, lat});
  Object.assign(view, {lon: next.lon, lat: next.lat});
}

function getMarkers(sessions, locations) {
  const groups = new Map();
  for (const session of sessions) {
    if (['create-rejected', 'deleting'].includes(session.status)) continue;
    const location = locations.find(item => item.Provider === session.provider && item.Name === session.destination);
    const city = session.destination.split(',')[0].normalize('NFD').replace(/\p{M}|\./gu, '')
      .trim().toLowerCase().replace(/ (?:expansion|\d+)$/, '');
    const {Latitude, Longitude} = location || {};
    const coordinates = Number.isFinite(Latitude) && Math.abs(Latitude) <= 90 &&
      Number.isFinite(Longitude) && Math.abs(Longitude) <= 180
      ? [Latitude, Longitude]
      : cityCoordinates.get(city) || cityCoordinates.get(city.replace(/ [a-z]{2}$/, ''));
    if (!coordinates) continue;
    const [lat, lon] = coordinates;
    const id = `${lat},${lon}`;
    const marker = groups.get(id) || {id, lat, lon, city: session.destination, sessions: []};
    marker.sessions.push(session);
    groups.set(id, marker);
  }
  return [...groups.values()];
}

function panGlobe(canvas, view, dx, dy) {
  const size = Math.min(canvas.clientWidth, canvas.clientHeight);
  if (!size) return;
  const sensitivity = 135 / (size * view.zoom);
  view.lon -= dx * sensitivity;
  view.lat = clamp(view.lat + dy * sensitivity, -89, 89);
}

function zoomGlobe(_canvas, view, factor) {
  view.zoom = clamp(view.zoom * factor, .75, 1.65);
}

function globeProjection(context, width, height, view, dark) {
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
  for (const line of globeMesh) {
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

  return project;
}

function drawCosmos(canvas, view, markers, selected, globe, twinkle = false) {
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
  const projectGlobe = globe ? globeProjection(context, width, height, view, dark) : null;
  const {unit, cx, cy} = mapLayout(canvas, view);
  if (!globe && !unit) return [];

  const animationTime = twinkle ? performance.now() : 0;
  const phase = animationTime / 740;
  context.fillStyle = dark ? '#dedee0' : '#35353a';
  const mapDotSize = clamp(unit * .55, .7, 1.65);
  for (let group = 0; group < 3; group++) {
    context.globalAlpha = (dark ? .56 : .54) + (dark ? .09 : .06) * Math.sin(phase + group * 2.094);
    for (let index = group; index < landPoints.length; index += 3) {
      if (projectGlobe) {
        const {x, y, depth} = projectGlobe(globePoints[index]);
        if (depth <= .015) continue;
        const size = dark ? 1 + depth * .65 : .55 + depth * .95;
        context.fillRect(x - size / 2, y - size / 2, size, size);
      } else {
        const [lat, lon] = landPoints[index];
        context.fillRect(cx + lon * unit - mapDotSize / 2, cy - lat * unit - mapDotSize / 2, mapDotSize, mapDotSize);
      }
    }
  }
  context.globalAlpha = 1;

  return markers.flatMap(marker => {
    const {x, y, depth} = projectGlobe
      ? projectGlobe(sphere(marker.lat, marker.lon))
      : {x: cx + marker.lon * unit, y: cy - marker.lat * unit, depth: 1};
    if (depth < 0) return [];
    const active = marker.id === selected;
    const pulse = twinkle ? (1 - Math.cos(animationTime / 270 + marker.lon * radians)) / 2 : 0;
    context.beginPath();
    context.arc(x, y, (active ? 12 : 9) + pulse * 8, 0, Math.PI * 2);
    context.fillStyle = dark ? '#3fe397' : '#209963';
    context.globalAlpha = .23 - pulse * .16;
    context.fill();
    context.globalAlpha = 1;
    context.beginPath();
    context.arc(x, y, active ? 5 : 4, 0, Math.PI * 2);
    context.fillStyle = dark ? '#68ffae' : '#168254';
    context.shadowColor = '#68ffae';
    context.shadowBlur = 12;
    context.fill();
    context.shadowBlur = 0;
    return [{x, y, marker}];
  });
}

export default function Cosmos({sessions, locations, onDetails}) {
  const markers = useMemo(() => getMarkers(sessions, locations), [sessions, locations]);
  const [selectedId, setSelectedId] = useState(markers[0]?.id);
  const [openedId, setOpenedId] = useState(null);
  const opened = markers.find(marker => marker.id === openedId);
  const selected = markers.find(marker => marker.id === selectedId) || markers[0];
  const canvas = useRef(null);
  const [globe, setGlobe] = useState(() => matchMedia(mobileQuery).matches);
  const mapView = useRef({lat: 0, lon: 0, zoom: 1});
  const globeView = useRef({lat: selected?.lat ?? 24, lon: selected?.lon ?? 4, zoom: 1});
  const view = globe ? globeView : mapView;
  const pan = globe ? panGlobe : panMap;
  const zoom = globe ? zoomGlobe : zoomMap;
  const pointers = useRef(new Map());
  const dragged = useRef(false);
  const render = useRef(() => {});

  useEffect(() => {
    const media = matchMedia(mobileQuery);
    function update() {
      setGlobe(media.matches);
    }
    media.addEventListener('change', update);
    update();
    return () => media.removeEventListener('change', update);
  }, []);

  useEffect(() => {
    const element = canvas.current;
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
        drawCosmos(element, view.current, markers, selected?.id, globe, !reduceMotion.matches);
      });
    }
    function wheel(event) {
      event.preventDefault();
      const delta = event.deltaY * (event.deltaMode === 1 ? 16 : event.deltaMode === 2 ? element.clientHeight : 1);
      zoom(element, view.current, Math.exp(-delta * .0014));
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
  }, [globe, markers, selected, view, zoom]);

  function focusMarker(marker) {
    setSelectedId(marker.id);
    setOpenedId(marker.id);
    Object.assign(view.current, {lat: marker.lat, lon: marker.lon});
    render.current();
  }

  function zoomBy(factor) {
    zoom(canvas.current, view.current, factor);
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
    pan(event.currentTarget, view.current, dx, dy);
    render.current();
  }

  function stopPointer(event, cancelled = false) {
    if (!pointers.current.delete(event.pointerId) || cancelled || dragged.current || pointers.current.size) return;
    const element = event.currentTarget;
    const bounds = element.getBoundingClientRect();
    const points = drawCosmos(element, view.current, markers, selected?.id, globe);
    let hit;
    let nearest = 16;
    for (const point of points) {
      const distance = Math.hypot(point.x - event.clientX + bounds.left, point.y - event.clientY + bounds.top);
      if (distance < nearest) {
        hit = point;
        nearest = distance;
      }
    }
    if (hit) focusMarker(hit.marker);
  }

  return <Card className="cosmos" aria-label={globe ? 'Globe des VPN' : 'Carte mondiale des VPN'}>
    <div className="cosmos-stage">
      <canvas ref={canvas} tabIndex={0} aria-label={globe ? 'Globe interactif' : 'Carte interactive'} aria-describedby="cosmos-help"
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
          const direction = {ArrowLeft: [40, 0], ArrowRight: [-40, 0], ArrowUp: [0, 40], ArrowDown: [0, -40]}[event.key];
          if (direction) {
            event.preventDefault();
            pan(event.currentTarget, view.current, ...direction);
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
              <strong>{providerNames[session.provider] || session.provider}</strong>
              <Badge tone={tone}>{label}</Badge>
            </div>
            <p className="muted">{session.shared
              ? free + '/' + session.shared.capacity + ' places libres'
              : 'VPN individuel'}</p>
            <Button onClick={() => onDetails(session.name)}>Ouvrir les détails du VPN</Button>
          </div>;
        })}
      </Card>}
      <div className="cosmos-controls" role="group" aria-label={globe ? 'Zoom du globe' : 'Zoom de la carte'}>
        <Button onClick={() => zoomBy(1.16)} aria-label={globe ? 'Agrandir le globe' : 'Agrandir la carte'}>+</Button>
        <Button onClick={() => zoomBy(1 / 1.16)} aria-label={globe ? 'Réduire le globe' : 'Réduire la carte'}>−</Button>
      </div>
    </div>
    <div className="cosmos-footer">
      <p className="muted" id="cosmos-help">{globe
        ? 'Fais tourner le globe en le faisant glisser ou avec les flèches. Zoome avec deux doigts, la molette ou les boutons.'
        : 'Zoome avec la molette, deux doigts ou les boutons. Une fois la carte agrandie, déplace-la en la faisant glisser ou avec les flèches.'}</p>
      {markers.length ? <div className="cosmos-locations" aria-label="Emplacements des serveurs">
        {markers.map(marker => <Button key={marker.id} aria-pressed={marker.id === selected?.id} onClick={() => focusMarker(marker)}>
          <span className="cosmos-dot" aria-hidden="true"/>{marker.city}{marker.sessions.length > 1 && ' · ' + marker.sessions.length}
        </Button>)}
      </div> : <p className="muted">Aucun emplacement à afficher.</p>}
    </div>
  </Card>;
}
