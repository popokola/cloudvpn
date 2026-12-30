import {useEffect, useLayoutEffect, useRef, useState} from 'react';
import {toast} from 'sonner';
import {api, useQuery} from './state';
import {Badge, Button, ButtonGroup, Card, CountryFlag, Feedback, Input, NativeSelect} from './ui';

export const providerNames = {vultr: 'Vultr', hetzner: 'Hetzner', linode: 'Linode'};
export const date = new Intl.DateTimeFormat('fr', {dateStyle: 'medium', timeStyle: 'short'});

const countries = new Intl.DisplayNames(['fr'], {type: 'region'});
const compareCities = new Intl.Collator('fr').compare;
const dollars = new Intl.NumberFormat('fr', {style: 'currency', currency: 'USD', maximumFractionDigits: 6});
const estimatedCost = (offer, hours) => Math.round(offer.hourly_usd * hours * 1e6) / 1e6;

function vultrQuote(options, hours) {
  if (!options) return null;
  const {preferred, cheapest, budget_cents} = options;
  const withinBudget = offer => offer && estimatedCost(offer, hours) * 100 <= budget_cents + 1e-8;
  const offer = withinBudget(preferred) ? preferred : cheapest;
  return offer
    ? {...offer, budget_cents, estimate_usd: estimatedCost(offer, hours), allowed: withinBudget(offer)}
    : {budget_cents, allowed: false};
}
const continents = {
  US: 'Amérique du Nord', NL: 'Europe', GB: 'Europe', IT: 'Europe',
  DE: 'Europe', FI: 'Europe', FR: 'Europe', SE: 'Europe', ES: 'Europe',
  CA: 'Amérique du Nord', BR: 'Amérique du Sud', JP: 'Asie-Pacifique', AU: 'Asie-Pacifique',
  IN: 'Asie-Pacifique', ID: 'Asie-Pacifique', SG: 'Asie-Pacifique'
};

export function displayName(account) {
  return [account.first_name, account.last_name].filter(Boolean).join(' ') || account.email;
}

export function Brand({toggle, toggleIcon}) {
  const logo = <img className="mark" src="/cloudvpn-icon.png" width="32" height="32" alt=""/>;
  return <div className="brand">
    {toggle ? <span className="rail-static-mark">{logo}</span> : logo}
    <span className="brand-label">CloudVPN</span>
    {toggle && <Button variant="ghost" className="rail-toggle" {...toggle}>
      {logo}
      <span className="rail-toggle-icon">{toggleIcon}</span>
    </Button>}
  </div>;
}

function formValues(form) {
  return Object.fromEntries(new FormData(form));
}

export function useMutation() {
  const [pending, setPending] = useState(false);
  const [notice, setNotice] = useState({});
  async function run(action, success = '') {
    setPending(true);
    setNotice({});
    try {
      const result = await action();
      setNotice({message: success});
      return result;
    } catch (error) {
      setNotice({message: error.message, error: true});
    } finally {
      setPending(false);
    }
  }
  return {pending, notice, run};
}

export function Login({onLogin, startupError, retry}) {
  const login = useMutation();
  const deadline = useRef(0);
  const [wait, setWait] = useState(0);
  useEffect(() => {
    if (!wait) return;
    const timer = setTimeout(() => setWait(Math.max(0, Math.ceil((deadline.current - Date.now()) / 1000))), 1000);
    return () => clearTimeout(timer);
  }, [wait]);
  return <main className="login-screen">
    <Card className="login-panel" aria-labelledby="login-title">
      <header>
        <Brand/>
        <h1 id="login-title">Connexion</h1>
      </header>
      <form className="fields" onSubmit={event => {
        event.preventDefault();
        const body = formValues(event.currentTarget);
        if (wait || login.pending) return;
        login.run(async () => {
          try {
            onLogin(await api('/login', {method: 'POST', body}));
          } catch (error) {
            if (error.status !== 429 || !(error.retryAfter > 0)) throw error;
            deadline.current = Date.now() + error.retryAfter * 1000;
            setWait(error.retryAfter);
          }
        });
      }}>
        <label>E-mail <Input name="email" type="email" autoComplete="username" required/></label>
        <label>Mot de passe <Input name="password" type="password" autoComplete="current-password" required/></label>
        <Button type="submit" variant="primary" disabled={login.pending || wait > 0}>{wait ? 'Réessayer dans ' + wait + ' s' : login.pending ? 'Connexion…' : 'Se connecter'}</Button>
        {wait > 0 && <p role="status">Trop de tentatives de connexion.</p>}
        <Feedback {...(login.notice.message ? login.notice : {message: startupError, error: true})}/>
      </form>
      {startupError && startupError !== 'Ta connexion a expiré.' && <Button onClick={retry}>Réessayer</Button>}
    </Card>
  </main>;
}

function durationLabel(hours) {
  return hours >= 24 && hours % 24 === 0 ? hours / 24 + ' j' : hours + ' h';
}

function DestinationList({children}) {
  const list = useRef(null);
  const [scrollDirection, setScrollDirection] = useState(null);

  useLayoutEffect(() => {
    const element = list.current;
    function updateScrollDirection() {
      const maxScroll = element.scrollHeight - element.clientHeight;
      setScrollDirection(maxScroll <= 1 ? null : maxScroll - element.scrollTop > 1 ? 'down' : 'up');
    }
    const observer = new ResizeObserver(updateScrollDirection);
    observer.observe(element);
    observer.observe(element.firstElementChild);
    element.addEventListener('scroll', updateScrollDirection, {passive: true});
    updateScrollDirection();
    return () => {
      observer.disconnect();
      element.removeEventListener('scroll', updateScrollDirection);
    };
  }, []);

  const down = scrollDirection === 'down';
  return <>
    <div ref={list} className="destination-list" role="region" aria-label="Destinations disponibles" tabIndex={0}>
      <div>{children}</div>
    </div>
    {scrollDirection && <Button variant="ghost" className="destination-scroll-hint" onClick={() => {
      const element = list.current;
      const behavior = window.matchMedia('(prefers-reduced-motion: reduce)').matches ? 'instant' : 'smooth';
      element.scrollTo({top: down ? element.scrollTop + element.clientHeight * .8 : 0, behavior});
    }}>
      {down ? 'Plus de destinations' : 'Revenir en haut'}
      <span aria-hidden="true">{down ? '↓' : '↑'}</span>
    </Button>}
  </>;
}

const capacityNumber = new Intl.NumberFormat('fr', {maximumFractionDigits: 2});
const networkReferences = {
  linode: 'https://techdocs.akamai.com/cloud-computing/docs/shared-cpu-compute-instances',
  vultr: 'https://docs.vultr.com/support/platform/billing/how-are-bandwidth-caps-calculated',
  hetzner: 'https://docs.hetzner.com/cloud/technical-details/faq/'
};

function PublicVPNCapacity({location, offer, capacity, rate, setRate}) {
  const provider = location.Provider;
  const network = useQuery(provider === 'vultr' ? null : '/vpn-network?' + new URLSearchParams({
    provider, region: location.Region
  }));
  const plan = provider === 'vultr' ? offer : network.data;
  const [customSpeed, setCustomSpeed] = useState(null);
  const [usedPercent, setUsedPercent] = useState('85');
  const [trafficDirections, setTrafficDirections] = useState('1');
  const defaultSpeed = plan?.outbound_mbps || (provider === 'hetzner' ? 300 : '');
  const speed = Number(customSpeed ?? defaultSpeed);
  const percent = Number(usedPercent);
  const directions = Number(trafficDirections);
  const budget = speed > 0 && percent >= 1 && percent <= 100 ? speed * percent / 100 : 0;
  const suggested = capacity && budget ? Math.min(1000, Math.floor(speed * percent / (10 * capacity * directions)) / 10) : 0;
  const total = capacity * rate * directions;
  const transfer = plan?.transfer_bytes || plan?.transfer_gb * 1e9 || 0;
  const quota = plan?.transfer_bytes
    ? capacityNumber.format(transfer / 2 ** 40) + ' Tio'
    : capacityNumber.format(transfer / 1e12) + ' To';
  const fullSpeedHours = transfer && total ? transfer * 8 / (total * 1e6 * 3600) : 0;

  return <fieldset className="public-capacity">
    <legend>Calculateur de capacité</legend>
    <p className="muted">
      {plan?.plan ? plan.plan + ' · ' : ''}
      {plan?.outbound_mbps
        ? capacityNumber.format(plan.outbound_mbps) + ' Mbit/s sortants annoncés.'
        : provider === 'hetzner'
          ? 'Hetzner indique environ 300 à 500 Mbit/s sur ses hôtes partagés.'
          : 'Renseigne le débit sortant mesuré ou annoncé pour ton VPS.'}
    </p>
    <p className="muted">
      {network.pending ? 'Chargement du quota de transfert…'
        : transfer ? quota + ' de transfert mensuel inclus pour ce plan.'
          : 'Quota mensuel indisponible pour ce plan.'}{' '}
      <a href={networkReferences[provider]} target="_blank" rel="noopener noreferrer">Documentation {providerNames[provider]}</a>
    </p>
    <div className="public-capacity-fields">
      <label className="duration-field-label">
        Débit sortant de référence (Mbit/s)
        <Input type="number" inputMode="decimal" min="0.1" step="any"
          value={customSpeed ?? defaultSpeed} onChange={event => setCustomSpeed(event.target.value)}/>
      </label>
      <label className="duration-field-label">
        Part du débit à utiliser (%)
        <Input type="number" inputMode="numeric" min="1" max="100" step="1"
          value={usedPercent} onChange={event => setUsedPercent(event.target.value)}/>
      </label>
      <label className="duration-field-label">
        Trafic à pleine vitesse
        <NativeSelect value={trafficDirections} onChange={event => setTrafficDirections(event.target.value)}>
          <option value="1">Un sens dominant</option>
          <option value="2">Envoi et réception simultanés</option>
        </NativeSelect>
      </label>
    </div>
    {budget > 0 && capacity > 0 && <div className="public-capacity-result">
      <p role="status">
        {suggested > 0
          ? <><strong>{capacityNumber.format(suggested)} Mbit/s par client</strong> conseillés pour {capacity} connexions et un budget de {capacityNumber.format(budget)} Mbit/s.</>
          : 'Le débit disponible par client est inférieur au minimum de 0,1 Mbit/s.'}
      </p>
      {suggested > 0 && <Button variant="outline" type="button" onClick={() => setRate(String(suggested))}>Appliquer ce débit</Button>}
    </div>}
    {budget > 0 && total > budget && <p className="hint" role="status">
      À pleine charge, le réglage choisi demande {capacityNumber.format(total)} Mbit/s, au-delà du budget estimé.
    </p>}
    {fullSpeedHours > 0 && <p className="muted">
      À pleine charge, le quota mensuel entier correspond à environ {capacityNumber.format(fullSpeedHours)} h de trafic continu,
      hors prorata et consommation déjà utilisée.
    </p>}
    <small className="duration-limit">Le débit réel dépend du CPU et du réseau. Le VPS compte l’envoi des clients vers Internet et le renvoi des téléchargements vers les clients dans son débit sortant.</small>
  </fieldset>;
}

export function CreatePage({account, defaultRate, platform, locations = [], locationError, reloadLocations, linodeLoading, sessions, draft, setDraft, onCreated}) {
  const create = useMutation();
  const [vpnType, setVPNType] = useState('shared');
  const [rateMbps, setRateMbps] = useState(String(defaultRate));
  const [publicRate, setPublicRate] = useState(String(defaultRate));
  const [publicSlots, setPublicSlots] = useState('10');
  const useShared = Boolean(platform?.shared_vpn && vpnType !== 'individual');
  const usePublic = useShared && vpnType === 'public';
  const rate = Number(usePublic ? publicRate : rateMbps);
  const capacity = Number(publicSlots);
  const validCapacity = Number.isInteger(capacity) && capacity >= 1 && capacity <= 100;
  const validRate = !useShared || (usePublic
    ? rate >= 0.1 && rate <= 1000 && Math.round(rate * 10) / 10 === rate
    : Number.isInteger(rate) && rate >= 1 && rate <= 100);
  const [step, setStep] = useState(1);
  const [sort, setSort] = useState('region');
  const stepHeading = useRef(null);
  const moveFocus = useRef(false);
  const destinationSize = useRef(null);

  useLayoutEffect(() => {
    const frame = destinationSize.current;
    if (!frame) return;
    const content = frame.firstElementChild;
    const reducedMotion = window.matchMedia('(prefers-reduced-motion: reduce)');
    let height = content.getBoundingClientRect().height;
    let animation;
    const observer = new ResizeObserver(() => {
      const nextHeight = content.getBoundingClientRect().height;
      if (nextHeight === height) return;
      const startHeight = animation?.playState === 'running' ? frame.getBoundingClientRect().height : height;
      height = nextHeight;
      animation?.cancel();
      if (reducedMotion.matches) return;
      animation = frame.animate([
        {height: startHeight + 'px', overflow: 'clip'},
        {height: nextHeight + 'px', overflow: 'clip'}
      ], {duration: 220, easing: 'ease-out'});
    });
    observer.observe(content);
    return () => {
      observer.disconnect();
      animation?.cancel();
    };
  }, [step]);


  useLayoutEffect(() => {
    if (!moveFocus.current) return;
    moveFocus.current = false;
    stepHeading.current?.focus({preventScroll: true});
    stepHeading.current?.scrollIntoView({block: 'nearest'});
  }, [step]);

  function goToStep(next) {
    moveFocus.current = true;
    setStep(next);
  }
  const options = locations.filter(location => location.Provider === draft.provider);
  const legacyLinodeCities = {'fr-par': 'linode-fr-paris', 'gb-lon': 'linode-gb-london', 'us-iad': 'linode-us-washington-dc'};
  const savedLocation = draft.provider === 'linode' ? legacyLinodeCities[draft.location] || draft.location : draft.location;
  const selected = options.find(location => location.ID === savedLocation)
    || options.find(location => location.ID === 'ams') || options[0];
  const byPrice = sort === 'price';
  const isLinode = draft.provider === 'linode';
  const cityPrices = useQuery(byPrice && !isLinode && selected
    ? '/location-prices?' + new URLSearchParams({provider: selected.Provider})
    : null);
  const priceByID = isLinode ? Object.fromEntries(options.map(location => [location.ID, location.hourly_usd])) : cityPrices.data?.hourly;
  const priceFormat = isLinode ? dollars : cityPrices.data && new Intl.NumberFormat('fr', {
    style: 'currency', currency: cityPrices.data.currency, maximumFractionDigits: 6
  });
  const groups = new Map();
  for (const location of options) {
    const continent = continents[location.Country] || 'Autres destinations';
    if (!groups.has(continent)) groups.set(continent, []);
    groups.get(continent).push(location);
  }
  if (byPrice) {
    for (const group of groups.values()) {
      group.sort((a, b) => (priceByID?.[a.ID] ?? Infinity) - (priceByID?.[b.ID] ?? Infinity) || compareCities(a.Name, b.Name));
    }
  }
  const atLimit = !account.admin && sessions.data?.some(session => session.status !== 'create-rejected');
  const [duration, setDuration] = useState(() => {
    const savedHours = Number(draft.hours);
    return savedHours >= 24 && savedHours % 24 === 0 && savedHours <= account.max_hours
      ? {amount: String(savedHours / 24), unit: '24'}
      : {amount: draft.hours, unit: '1'};
  });
  const unitsInHours = Number(duration.unit);
  const maxAmount = Math.floor(account.max_hours / unitsInHours);
  const hours = Number(duration.amount) * unitsInHours;
  const valid = Number.isInteger(Number(duration.amount)) && hours >= 1 && hours <= account.max_hours;

  function changeDuration(amount, unit) {
    setDuration({amount, unit});
    const number = Number(amount);
    const total = number * Number(unit);
    if (Number.isInteger(number) && total >= 1 && total <= account.max_hours) {
      setDraft({hours: String(total)});
    }
  }

  function changeUnit(unit) {
    const converted = hours / Number(unit);
    changeDuration(valid && Number.isInteger(converted) ? String(converted) : '', unit);
  }
  const mode = !useShared && platform?.automatic ? draft.mode || 'local' : 'mobile';
  const update = setDraft;
  const isVultr = selected?.Provider === 'vultr';
  const pricing = useQuery(isVultr
    ? '/vultr/offers?' + new URLSearchParams({location: selected.ID})
    : null);
  const quote = valid ? vultrQuote(pricing.data, hours) : null;
  const canCreate = selected && valid && validRate && (!usePublic || validCapacity) && sessions.data && !atLimit && !create.pending
    && (!isVultr || (quote?.allowed && !pricing.pending && !pricing.error));
  const durationPresets = [1, 2, 4, 24].filter(duration => duration <= account.max_hours);

  return <section className="view create-view">
    <h1>Créer un VPN</h1>
    <p className="intro">Étape {step} sur 2 · {step === 1 ? 'Choix de la destination' : 'Configuration du VPN'}</p>
    <form className="create-layout" onSubmit={event => {
      event.preventDefault();
      if (step === 1) {
        if (selected) goToStep(2);
        return;
      }
      if (!canCreate) return;
      create.run(async () => {
        await api('/sessions', {method: 'POST', body: {
          location: selected.ID, hours, auto: mode === 'local', shared: useShared,
          rate_mbps: useShared ? rate : 0, public_slots: usePublic ? capacity : 0
        }});
        onCreated();
      });
    }}>
      {step === 1 ? <Card className="panel create-step" aria-labelledby="destinations-title">
        <div className="section-head">
          <h2 id="destinations-title" className="step-heading" ref={stepHeading} tabIndex={-1}>Destination</h2>
          <div className="destination-controls">
            <ButtonGroup className="providers" aria-label="Fournisseur">
              {Object.entries(providerNames).filter(([provider]) =>
                provider !== 'linode' || platform?.linode).map(([provider, name]) =>
                <Button key={provider} variant="ghost" className="provider" aria-pressed={draft.provider === provider}
                  onClick={() => {
                    if (draft.provider !== provider) update({provider, location: ''});
                  }}>{name}</Button>
              )}
            </ButtonGroup>
            <label className="destination-sort">
              <span className="max-sm:sr-only">Trier par</span>
              <NativeSelect value={sort} onChange={event => setSort(event.target.value)}>
                <option value="region">Région</option>
                <option value="price">Prix croissant</option>
              </NativeSelect>
            </label>
          </div>
        </div>
        <div ref={destinationSize}>
          <div className="destination-content">
            <div className="destination-enter" key={draft.provider + (selected ? '-ready' : '-empty')}>
              <Feedback message={locationError} error/>
              {locationError && <Button className="retry-locations" onClick={reloadLocations}>Réessayer</Button>}
              {isLinode && !selected && !locationError && <p className="muted" role="status">
                {linodeLoading ? 'Chargement des destinations Linode…' : 'Aucune destination disponible pour ce plan Linode.'}
              </p>}
              {byPrice && cityPrices.pending && <p className="muted destination-price-status" role="status">Chargement des tarifs…</p>}
              {byPrice && cityPrices.error && <div className="destination-price-status">
                <Feedback message={cityPrices.error} error/>
                <Button onClick={cityPrices.reload}>Réessayer les tarifs</Button>
              </div>}
              {selected && <DestinationList>
                {[...groups].map(([continent, group]) => <fieldset className="region" key={continent}>
                  <legend>{continent}</legend>
                  <div className="cards">
                    {group.map(location => <label className="card" key={location.ID}>
                      <input type="radio" name="location" value={location.ID} checked={selected?.ID === location.ID}
                        onChange={() => update({provider: draft.provider, location: location.ID})}/>
                      <CountryFlag country={location.Country}/>
                      <span><span className="city">{location.Name}</span><span className="country">
                        {location.ID === 'ewr' ? 'États-Unis · New Jersey' : countries.of(location.Country)}
                      </span>
                        {(byPrice || isLinode) && priceFormat && <span className="country destination-price">
                          {priceByID?.[location.ID] === undefined
                            ? 'Tarif indisponible'
                            : `${location.Provider === 'vultr' ? 'Dès ' : ''}${priceFormat.format(priceByID[location.ID])}/h`}
                        </span>}
                      </span>
                      <svg className="location-indicator" width="16" height="16" viewBox="0 0 16 16" aria-hidden="true">
                        <path d="m3 8 3 3 7-6" fill="none" stroke="currentColor" strokeWidth="1.75"
                          strokeLinecap="round" strokeLinejoin="round"/>
                      </svg>
                    </label>)}
                  </div>
                </fieldset>)}
              </DestinationList>}
              {!selected && !locationError && <p className="muted" role="status">
                {locations.length ? 'Aucune destination disponible.' : 'Chargement des destinations…'}
              </p>}
            </div>
          </div>
        </div>
        <div className="destination-actions">
          <Button type="submit" variant="primary" disabled={!selected}>Continuer</Button>
        </div>
      </Card> : <>
        <Card className="panel create-step destination-recap" aria-label="Destination choisie">
          {selected && <>
            <CountryFlag country={selected.Country}/>
            <div className="destination-recap-label">
              <strong>{selected.Name}</strong>
              <span className="muted">
                {countries.of(selected.Country)} · {providerNames[selected.Provider]}
              </span>
            </div>
          </>}
          <Button variant="ghost" aria-label="Modifier la destination" disabled={create.pending}
            onClick={() => goToStep(1)}>Modifier</Button>
        </Card>
        <Card className="panel create-step" aria-labelledby="settings-title">
          <h2 id="settings-title" className="step-heading" ref={stepHeading} tabIndex={-1}>Durée et connexion</h2>
          <div className="vpn-type-picker">
            <h2 id="vpn-type-title">Type de VPN</h2>
            <ButtonGroup className="vpn-type-options" aria-labelledby="vpn-type-title" aria-describedby="vpn-type-help">
              <Button aria-pressed={useShared && !usePublic} disabled={!platform?.shared_vpn} onClick={() => setVPNType('shared')}>Partagé · 5 places</Button>
              <Button aria-pressed={usePublic} disabled={!platform?.shared_vpn} onClick={() => setVPNType('public')}>Public</Button>
              <Button aria-pressed={!useShared} onClick={() => setVPNType('individual')}>Individuel · 1 profil</Button>
            </ButtonGroup>
            <p id="vpn-type-help" className="muted">{!platform?.shared_vpn
              ? 'La création d’un VPN partagé nécessite une API CloudVPN publique en HTTPS.'
              : usePublic
                ? 'Les comptes CloudVPN peuvent rejoindre ce serveur. Les places inactives sont libérées automatiquement.'
                : useShared
                ? 'Les clients peuvent rejoindre ce serveur, ou tu peux leur attribuer une place.'
                : 'Ce serveur est réservé à ton profil WireGuard.'}</p>
          </div>
          <div className="create-settings">
            <div className="duration-field">
              <p id="quick-duration-label" className="duration-field-label">Durées rapides</p>
              <ButtonGroup className="duration-presets" aria-labelledby="quick-duration-label">
                {durationPresets.map(preset => <Button key={preset} aria-pressed={valid && hours === preset}
                  onClick={() => changeDuration(preset === 24 ? '1' : String(preset), preset === 24 ? '24' : '1')}>
                  {durationLabel(preset)}
                </Button>)}
              </ButtonGroup>
            </div>
            <div className="duration-field">
              <label className="duration-field-label" htmlFor="create-duration">Ajuster la durée</label>
              <div className="duration-input">
                <Input id="create-duration" type="number" inputMode="numeric" min="1" max={maxAmount} step="1" required
                  aria-describedby="duration-limit" value={duration.amount}
                  onChange={event => changeDuration(event.target.value, duration.unit)}/>
                <div className="create-desktop duration-unit-select">
                  <NativeSelect aria-label="Unité de durée" value={duration.unit}
                    disabled={account.max_hours < 24} onChange={event => changeUnit(event.target.value)}>
                    <option value="1">Heures</option>
                    {account.max_hours >= 24 && <option value="24">Jours</option>}
                  </NativeSelect>
                </div>
              </div>
              {account.max_hours >= 24 && <ButtonGroup className="create-mobile duration-units" aria-label="Unité de durée">
                <Button aria-pressed={duration.unit === '1'} onClick={() => changeUnit('1')}>Heures</Button>
                <Button aria-pressed={duration.unit === '24'} onClick={() => changeUnit('24')}>Jours</Button>
              </ButtonGroup>}
              <small id="duration-limit" className="duration-limit">
                Maximum {maxAmount} {duration.unit === '24' ? 'j' : 'h'} · suppression prévue une minute avant l’échéance
              </small>
            </div>
            {usePublic && <label className="duration-field duration-field-label">
              Connexions simultanées maximum
              <Input type="number" inputMode="numeric" min="1" max="100" step="1" required
                value={publicSlots} onChange={event => setPublicSlots(event.target.value)}/>
            </label>}
            {useShared && <label className="duration-field duration-field-label">
              Débit maximal par client (Mbit/s)
              <Input type="number" inputMode={usePublic ? 'decimal' : 'numeric'}
                min={usePublic ? 0.1 : 1} max={usePublic ? 1000 : 100} step={usePublic ? 0.1 : 1} required
                value={usePublic ? publicRate : rateMbps} onChange={event => (usePublic ? setPublicRate : setRateMbps)(event.target.value)}
                aria-describedby="shared-rate-help"/>
              <small id="shared-rate-help" className="duration-limit">Même limite en envoi et en réception.</small>
            </label>}
            {usePublic && selected && <PublicVPNCapacity key={selected.ID} location={selected} offer={quote}
              capacity={validCapacity ? capacity : 0} rate={validRate ? rate : 0} setRate={setPublicRate}/>}
            {!useShared && platform?.automatic && <label className="duration-field duration-field-label">Mode de connexion
              <NativeSelect value={mode} onChange={event => update({mode: event.target.value})}>
                <option value="mobile">Importer dans WireGuard</option>
                <option value="local">Ce PC Linux · mode automatique</option>
              </NativeSelect>
            </label>}
            {isLinode && valid && priceByID?.[selected?.ID] > 0 && <p className="create-price-detail">
              Estimation Linode · {priceFormat.format(priceByID[selected.ID] * hours)} pour {durationLabel(hours)}
            </p>}
            {isVultr && valid && <section className="create-price" aria-label={`Coût estimé pour ${durationLabel(hours)}`} aria-live="polite">
              {pricing.pending && <p className="muted">Vérification du tarif Vultr…</p>}
              <Feedback message={pricing.error} error/>
              {pricing.error && <Button onClick={pricing.reload}>Réessayer l’estimation</Button>}
              {quote?.plan && <>
                <Card className="create-price-box">
                  <span className="create-price-label">Total :</span>
                  <p className="create-price-total">{dollars.format(quote.estimate_usd)}</p>
                </Card>
                <p className="create-price-detail">{quote.plan} · {dollars.format(quote.hourly_usd)}/h</p>
                <p className="create-price-detail">Simulation sur un mois · {dollars.format(quote.monthly_usd)}</p>
                {quote.monthly_usd > 5 && <p className="create-price-warning">Dépasse le seuil de 5 $ US/mois.</p>}
                {!quote.allowed && <Feedback error message={`Toutes les offres Vultr compatibles à ${selected.Name} dépassent ${dollars.format(quote.budget_cents / 100)} pour cette durée.`}/>}
              </>}
              {quote && !quote.plan && <Feedback error message="Aucun plan Vultr compatible et tarifé dans cette ville."/>}
            </section>}
          </div>
          <div className="create-confirm">
            <div className="create-confirm-info">
              <p className="muted">{useShared
                ? 'Le serveur démarre avec cinq places libres. Les clients pourront le rejoindre depuis VPN actifs.'
                : mode === 'local'
                  ? 'Le tunnel WireGuard se connectera automatiquement sur ce PC.'
                  : 'Après la création, télécharge ton profil dans VPN actifs pour l’importer dans WireGuard.'}</p>
              {atLimit && <p className="muted create-limit">Un VPS est déjà en cours. <a href="#sessions">Voir les VPN actifs</a></p>}
              <Feedback message={sessions.error} error/>
              <Feedback {...create.notice}/>
            </div>
            <Button type="submit" className="create-submit" variant="primary" disabled={!canCreate}>
              {create.pending ? 'Création…' : 'Créer le VPN'}
            </Button>
          </div>
        </Card>
      </>}
    </form>
  </section>;
}

const deviceIcons = {
  browser: 'M5 4h14a2 2 0 0 1 2 2v12a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V6a2 2 0 0 1 2-2ZM3 9h18M7 6.5h.01M10 6.5h.01',
  laptop: 'M4 16V6a2 2 0 0 1 2-2h12a2 2 0 0 1 2 2v10M4 16h16l2 3H2z',
  refresh: 'M20 5v5h-5M4 19v-5h5M20 10a8.25 8.25 0 0 0-15-3M4 14a8.25 8.25 0 0 0 15 3',
  logout: 'M10 4H5a2 2 0 0 0-2 2v12a2 2 0 0 0 2 2h5M10 12h11m-5-5 5 5-5 5'
};

function DeviceIcon({name}) {
  return <svg aria-hidden="true" width="16" height="16" viewBox="0 0 24 24" fill="none"
    stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round">
    <path d={deviceIcons[name]}/>
  </svg>;
}

function Devices({devices}) {
  const revoke = useMutation();
  return <Card className="security shadow-none" aria-labelledby="security-title">
    <header>
      <h2 id="security-title"><span className="sr-only">Sécurité · </span>Appareils connectés</h2>
      <Button variant="ghost" className="device-refresh" aria-label="Actualiser les appareils" title="Actualiser"
        aria-busy={devices.pending} disabled={devices.pending || revoke.pending} onClick={devices.reload}>
        <DeviceIcon name="refresh"/>
      </Button>
    </header>
    <Feedback message={devices.error} error/>
    {!devices.data && devices.pending && <p className="muted" role="status">Chargement des appareils…</p>}
    {devices.data?.map(device => <div className="device-row" key={device.id}>
      <DeviceIcon name={device.name === 'CloudVPN pour Mac' ? 'laptop' : 'browser'}/>
      <div>
        <strong>{device.name}</strong>
        <time dateTime={device.seen} title="Dernière actualisation de la session">
          <span className="sr-only">Session actualisée le </span>{date.format(new Date(device.seen))}
        </time>
      </div>
      {device.current ? <Badge tone="ok">Cet appareil</Badge>
        : <Button variant="ghost" className="device-logout" disabled={revoke.pending || devices.pending}
          title="Déconnecter" aria-label={'Déconnecter ' + device.name}
          onClick={() => {
            if (!confirm('Déconnecter « ' + device.name + ' » de ton compte CloudVPN ?')) return;
            revoke.run(async () => {
              await api('/me/devices/' + device.id, {method: 'DELETE'});
              devices.reload();
            }, 'Appareil déconnecté.');
          }}><DeviceIcon name="logout"/><span>Déconnecter</span></Button>}
    </div>)}
    <Feedback {...revoke.notice}/>
  </Card>;
}

export function ProfilePage({account, onAccount}) {
  const update = useMutation();
  const devices = useQuery('/me/devices');
  return <section className="view form-view">
    <h1>Mon profil</h1>
    <Card className="panel form-panel">
      <form className="fields" onSubmit={event => {
        event.preventDefault();
        const form = event.currentTarget;
        const body = formValues(form);
        update.run(async () => {
          const updated = await api('/me', {method: 'PATCH', body});
          onAccount(updated);
          devices.reload();
          form.elements.password.value = '';
          form.elements.current_password.value = '';
        }, 'Profil enregistré.');
      }}>
        <div className="form-pair">
          <label>Prénom <Input name="first_name" defaultValue={account.first_name} autoComplete="given-name" maxLength="80"/></label>
          <label>Nom <Input name="last_name" defaultValue={account.last_name} autoComplete="family-name" maxLength="80"/></label>
        </div>
        <label>E-mail <Input name="email" type="email" defaultValue={account.email} autoComplete="email" required/></label>
        <label>Nouveau mot de passe <Input name="password" type="password" autoComplete="new-password" minLength="12"/></label>
        <label>Mot de passe actuel <Input name="current_password" type="password" autoComplete="current-password" aria-describedby="password-help"/></label>
        <p id="password-help" className="muted">Requis pour changer l’e-mail ou le mot de passe.</p>
        <Button type="submit" variant="primary" disabled={update.pending}>{update.pending ? 'Enregistrement…' : 'Enregistrer le profil'}</Button>
        <Feedback {...update.notice}/>
      </form>
    </Card>
    <Devices devices={devices}/>
  </section>;
}

export function BalancePage({linodeConfigured}) {
  const balance = useQuery('/admin/balance');
  const linode = useQuery('/admin/linode-cost');
  const cost = linode.data;
  const showLinode = linodeConfigured || cost?.tracked > 0 || cost?.missing_rate > 0;
  const month = cost && new Intl.DateTimeFormat('fr', {month: 'long', year: 'numeric', timeZone: 'UTC'})
    .format(new Date(cost.from));
  const info = balance.data;
  const money = info && new Intl.NumberFormat('fr', {style: 'currency', currency: info.currency});
  return <section className="view form-view billing-view">
    <h1>Solde</h1>
    <p className="intro">Facturation du compte fournisseur.</p>
    <Card className="panel form-panel">
      <div className="section-head">
        <h2>Vultr</h2>
        <Button disabled={balance.pending} onClick={balance.reload}>Actualiser</Button>
      </div>
      <Feedback message={balance.error} error/>
      {balance.pending && !info && <p className="muted">Chargement…</p>}
      {info && <dl className="balance-numbers">
        <div><dt>Solde du compte</dt><dd>{money.format(info.balance)}</dd></div>
        <div><dt>Frais en attente</dt><dd>{money.format(info.pending_charges)}</dd></div>
      </dl>}
    </Card>
    {showLinode && <Card className="panel form-panel">
      <div className="section-head">
        <h2>Linode · VPS CloudVPN</h2>
        <Button disabled={linode.pending} onClick={linode.reload}>Actualiser</Button>
      </div>
      <Feedback message={linode.error} error/>
      {linode.pending && !cost && <p className="muted">Chargement…</p>}
      {cost && <>
        <dl className="balance-numbers">
          <div><dt>Coût estimé · {month}</dt><dd>{cost.tracked > 0 || cost.missing_rate === 0 ? dollars.format(cost.amount_usd) : 'Indisponible'}</dd></div>
          <div><dt>VPS comptabilisés</dt><dd>{cost.tracked}</dd></div>
        </dl>
        {cost.missing_rate > 0 && <p className="hint">Tarif d’origine indisponible pour {cost.missing_rate} VPS. Le total est incomplet.</p>}
        <p className="muted">VPS CloudVPN actifs ou supprimés ce mois-ci. Estimation hors taxes, crédits et éventuels frais de transfert.</p>
      </>}
    </Card>}
    <div className="provider-billing-links">
      <a className="provider-billing" href="https://console.hetzner.com/" target="_blank" rel="noopener noreferrer">Facturation dans la console Hetzner</a>
      {showLinode && <a className="provider-billing" href="https://cloud.linode.com/account/billing"
        target="_blank" rel="noopener noreferrer">Facturation dans la console Linode</a>}
    </div>
  </section>;
}

export function ProviderSettingsPage() {
  const settings = useQuery('/admin/providers');
  const vultr = settings.data?.vultr;
  const save = useMutation();
  return <section className="view form-view provider-settings">
    <h1>Réglages</h1>
    <Card className="panel form-panel">
      <h2>Vultr</h2>
      {vultr && <p className="muted">{vultr.configured ? 'Configuré' : 'Configuration requise dans Coolify · VULTR_API_KEY et VULTR_OS_ID'}</p>}
      <Feedback message={settings.error} error/>
      {settings.error && <Button onClick={settings.reload}>Réessayer</Button>}
      {settings.pending && !settings.data && <p className="muted">Chargement…</p>}
      {vultr && <form className="fields" onSubmit={event => {
        event.preventDefault();
        const values = formValues(event.currentTarget);
        save.run(async () => {
          await api('/me/preferences', {
            method: 'PATCH',
            body: {vultr_budget_cents: Math.round(Number(values.budget) * 100), vultr_default_plan: values.plan}
          });
          toast.success('Réglages Vultr enregistrés');
        });
      }}>
        <label>Coût maximum par VPS pour la durée choisie ($ US)
          <Input name="budget" type="number" min="0.01" max="1000" step="0.01" required defaultValue={vultr.budget_cents / 100}/>
        </label>
        <label>Plan Vultr préféré
          <Input name="plan" maxLength="80" pattern="[a-z0-9\\-]+" defaultValue={vultr.default_plan} placeholder="vc2-1c-1gb"/>
        </label>
        <p className="muted">Le plan préféré est utilisé s’il est disponible et respecte le plafond. Sinon, CloudVPN choisit l’offre compatible la moins chère. Laisse ce champ vide pour toujours choisir la moins chère.</p>
        <Button type="submit" variant="primary" disabled={save.pending}>Enregistrer les réglages</Button>
        <Feedback {...save.notice}/>
      </form>}
    </Card>
    {settings.data && <>
      <Card className="panel form-panel">
        <h2>Hetzner</h2>
        <p className="muted">{settings.data.hetzner.configured ? 'Configuré' : 'Configuration requise dans Coolify · HCLOUD_TOKEN'}</p>
        <p>Type de serveur · <code>{settings.data.hetzner.default_plan}</code></p>
        <p className="muted">Modifiable via <code>HCLOUD_SERVER_TYPE</code>.</p>
      </Card>
      <Card className="panel form-panel">
        <h2>Linode</h2>
        <p className="muted">{settings.data.linode.configured ? 'Configuré' : 'Configuration requise dans Coolify · LINODE_TOKEN'}</p>
        <p>Plan · <code>{settings.data.linode.default_plan}</code></p>
        <p className="muted">Renseigne un jeton Linode avec accès en lecture et écriture aux instances. Le plan est modifiable via <code>LINODE_PLAN</code>.</p>
      </Card>
    </>}
  </section>;
}
