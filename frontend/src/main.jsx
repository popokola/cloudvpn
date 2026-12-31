import {useState} from 'react';
import {createRoot} from 'react-dom/client';
import {toast} from 'sonner';
import {api, useAccount, usePreferences, useQuery, useTheme, useView} from './state';
import {BalancePage, Brand, CreatePage, Login, ProfilePage, ProviderSettingsPage, displayName, useMutation} from './pages';
import {AccountsPage, HistoryPage, NewAccountPage} from './admin';
import {AttachPage} from './attachments';
import {StatisticsPage} from './statistics';
import {SessionsPage} from './sessions';
import {Feedback, Popover, Toaster} from './ui';
import 'sonner/dist/styles.css';
import './style.css';

const adminLinks = [
  ['attach', 'Rattacher un VPS'],
  ['accounts', 'Utilisateurs'],
  ['history', 'Historique'],
  ['balance', 'Solde'],
  ['settings', 'Réglages']
];

const iconPaths = {
  statistics: 'M3 3v18h18M8 16v-4m5 4V5m5 11V9',
  create: 'M12 5v14M5 12h14',
  attach: 'M9 15l6-6m-7 4-2 2a3.5 3.5 0 0 0 5 5l3-3m-4-10 3-3a3.5 3.5 0 0 1 5 5l-2 2',
  sessions: 'M12 22s7-3 7-10V5l-7-3-7 3v7c0 7 7 10 7 10Zm-3-10 2 2 4-4',
  accounts: 'M16 21v-2a4 4 0 0 0-4-4H6a4 4 0 0 0-4 4v2m20 0v-2a4 4 0 0 0-3-3.87M15 3.13a4 4 0 0 1 0 7.75M13 7a4 4 0 1 1-8 0 4 4 0 0 1 8 0Z',
  history: 'M3 12a9 9 0 1 1 2.64 6.36M3 5v7h7m2-4v4l3 2',
  balance: 'M20 8V5H5a2 2 0 0 0 0 4h15a2 2 0 0 1 2 2v7a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7m19 5h-5a2 2 0 0 0 0 4h5',
  settings: 'M4 7h16M4 17h16M8 4v6m8 4v6',
  external: 'M13 5h6v6m0-6-9 9m7-1v6H5V7h6',
  sidebar: 'M6 4h12a3 3 0 0 1 3 3v10a3 3 0 0 1-3 3H6a3 3 0 0 1-3-3V7a3 3 0 0 1 3-3Zm2 4v8'
};

function RailIcon({name}) {
  return <svg className="rail-icon" width="18" height="18" viewBox="0 0 24 24" fill="none"
    stroke="currentColor" strokeWidth="1.7" strokeLinecap="round" strokeLinejoin="round" aria-hidden="true">
    <path d={iconPaths[name]}/>
  </svg>;
}

const themes = [
  {id: 'light', name: 'Clair'},
  {id: 'dark', name: 'Sombre'},
  {id: 'system', name: 'Système'}
];

function ThemePicker({theme, setTheme}) {
  return <fieldset className="theme-picker">
    <legend>Apparence</legend>
    <div className="theme-options">
      {themes.map(option => <label className="theme-option" key={option.id}>
        <input type="radio" name="theme" checked={theme === option.id} onChange={() => setTheme(option.id)}/>
        <span className="theme-preview" data-preview={option.id} aria-hidden="true"><i/><i/></span>
        <span>{option.name}</span>
      </label>)}
    </div>
  </fieldset>;
}

function Avatar({account}) {
  const initials = [account.first_name, account.last_name].filter(Boolean).map(name => Array.from(name)[0]).join('')
    || Array.from(account.email)[0];
  return <span className="avatar" aria-hidden="true">{initials.toLocaleUpperCase('fr')}</span>;
}

function Sidebar({account, view, theme, setTheme, onLogout, loggingOut, compact, toggleCompact}) {
  const currentPage = view === 'account-new' ? 'accounts' : view;
  const nav = (id, label, close) => <a key={id} className={close ? 'menu-action' : 'nav-button'}
    href={'#' + id} onClick={close} aria-current={currentPage === id ? 'page' : undefined}
    aria-label={label} title={!close && compact ? label : undefined}>
    {!close && <RailIcon name={id}/>}
    <span className="nav-label">{label}</span>
  </a>;
  const otaLink = close => <a className={close ? 'menu-action' : 'nav-button'}
    href="https://ota-cloudvpn.c6x.dev/admin" target="_blank" rel="noopener noreferrer" onClick={close}
    aria-label="Tableau de bord OTA (nouvel onglet)" title={!close && compact ? 'Tableau de bord OTA' : undefined}>
    {!close && <RailIcon name="external"/>}
    <span className="nav-label">Tableau de bord OTA</span>
  </a>;
  const toggleLabel = compact ? 'Déplier le menu latéral' : 'Replier le menu latéral';

  return <aside className="rail" aria-label="Tableau de bord">
    <Brand toggle={{
      onClick: toggleCompact,
      'aria-controls': 'dashboard-navigation',
      'aria-expanded': !compact,
      'aria-label': toggleLabel,
      title: toggleLabel
    }} toggleIcon={<RailIcon name="sidebar"/>}/>
    <nav id="dashboard-navigation" className="navigation" aria-label="CloudVPN">
      {account.admin && nav('create', 'Créer un VPN')}
      {nav('sessions', 'VPN actifs')}
      {nav('statistics', 'Statistiques')}
      {account.admin && <div className="admin-nav">
        <p>Administration</p>
        {adminLinks.map(([id, label]) => nav(id, label))}
        {otaLink()}
      </div>}
    </nav>
    <Popover label={account.admin ? "Compte et administration" : "Options du compte"} trigger={<>
      <Avatar account={account}/>
      <span className="profile-label"><strong>{displayName(account)}</strong><small>{account.admin ? 'Administrateur' : 'Mon compte'}</small></span>
      <span className="profile-chevron" aria-hidden="true"/>
    </>}>
      {close => <>
        <div className="menu-account">
          <Avatar account={account}/>
          <div className="profile-label"><strong>{displayName(account)}</strong><small>{account.email}</small></div>
        </div>
        <div className="menu-divider"/>
        <a className="menu-action" href="#profile" onClick={close}>Mon profil</a>
        {account.admin && <nav className="mobile-admin" aria-label="Administration">
          <p>Administration</p>
          {adminLinks.map(([id, label]) => nav(id, label, close))}
          {otaLink(close)}
        </nav>}
        <ThemePicker theme={theme} setTheme={setTheme}/>
        <div className="menu-divider"/>
        <button type="button" className="menu-action menu-signout" disabled={loggingOut}
          onClick={() => {
            close();
            onLogout();
          }}>Se déconnecter</button>
      </>}
    </Popover>
    <p className="build-version">
      <span>Version {__BUILD_SHA__ || 'inconnue'}</span>
    </p>
  </aside>;
}

function Dashboard({account, setAccount, theme, setTheme}) {
  const route = useView(account.admin);
  const view = !account.admin && route === 'create' ? 'sessions' : route;
  const [compact, setCompact] = useState(false);
  const preferences = usePreferences(account, setTheme);
  const [defaultRate, setDefaultRate] = useState(account.preferences?.shared_rate_mbps || 10);

  async function saveDefaultRate(rate) {
    await api('/me/preferences', {method: 'PATCH', body: {shared_rate_mbps: rate}});
    setDefaultRate(rate);
  }
  const platform = useQuery('/platform');
  const locations = useQuery('/locations');
  const linodeLocations = useQuery(platform.data?.linode ? '/linode/locations' : null);
  const destinations = [...(locations.data || []), ...(linodeLocations.data || [])];
  const usingLinode = preferences.draft.provider === 'linode';
  const sessions = useQuery('/sessions?shared=1', 3000);
  const [attachedName, setAttachedName] = useState(null);
  const logout = useMutation();

  return <div className="dashboard" data-compact={compact}>
    <Sidebar compact={compact} toggleCompact={() => setCompact(value => !value)} account={account} view={view} theme={theme} setTheme={preferences.setTheme}
      loggingOut={logout.pending} onLogout={() => logout.run(() => api('/logout', {method: 'POST'}).then(() => setAccount(null)))}/>
    <main className="workspace">
      <Feedback {...logout.notice}/>
      <Feedback message={preferences.error} error/>
      {view === 'create' && <CreatePage
        account={account} defaultRate={defaultRate} platform={platform.data} locations={destinations} locationError={usingLinode ? linodeLocations.error : locations.error}
        linodeLoading={linodeLocations.pending}
        reloadLocations={usingLinode ? linodeLocations.reload : locations.reload} sessions={sessions} draft={preferences.draft} setDraft={preferences.setDraft}
        onCreated={() => {
          toast.success('Création du VPN lancée', {description: 'Suis son avancement dans VPN actifs.'});
          sessions.reload();
          location.hash = 'sessions';
        }}/>}
      {view === 'sessions' && <SessionsPage account={account} sessions={sessions} initialDetail={attachedName} clearDetail={setAttachedName} defaultRate={defaultRate} saveDefaultRate={saveDefaultRate}
        platform={platform.data} locations={destinations}/>}
      {view === 'attach' && account.admin && <AttachPage platform={platform.data} defaultRate={defaultRate} sessions={sessions} onReady={setAttachedName}/>}
      {view === 'statistics' && <StatisticsPage admin={account.admin}/>}
      {view === 'profile' && <ProfilePage account={account} onAccount={setAccount}/>}
      {view === 'accounts' && <AccountsPage account={account}/>}
      {view === 'account-new' && <NewAccountPage/>}
      {view === 'history' && <HistoryPage account={account}/>}
      {view === 'balance' && <BalancePage linodeConfigured={platform.data?.linode}/>}
      {view === 'settings' && <ProviderSettingsPage/>}
    </main>
  </div>;
}

function App() {
  const [theme, setTheme] = useTheme();
  const {account, setAccount, error, retry} = useAccount();

  if (account === undefined) {
    return <main className="login-screen"><div className="startup" role="status"><Brand/><p>Chargement…</p></div></main>;
  }
  if (!account) return <Login onLogin={setAccount} startupError={error} retry={retry}/>;
  return <>
    <Dashboard key={account.id} account={account} setAccount={setAccount} theme={theme} setTheme={setTheme}/>
    <Toaster theme={theme}/>
  </>;
}

createRoot(document.getElementById('root')).render(<App/>);
