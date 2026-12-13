import {useEffect, useState} from 'react';
import {ArrowDownCircle} from 'lucide-react';

const client = window.cloudvpn;

export function useUpdates() {
  const [state, setState] = useState({status: 'idle'});
  useEffect(() => {
    const unsubscribe = client.onUpdate(setState);
    client.updateState().then(setState);
    return unsubscribe;
  }, []);
  return state;
}

export function UpdatePanel({state}) {
  const {status, installed, version, progress, error} = state;
  const labels = {
    idle: 'Vérification au démarrage', checking: 'Recherche en cours…', current: 'CloudVPN est à jour.',
    available: 'Version ' + version + ' disponible', downloading: 'Téléchargement de la version ' + version + '…',
    ready: 'Version ' + version + ' vérifiée et prête à installer.', installing: 'Installation en cours…',
    error: 'Vérification impossible.'
  };
  return <section className="appearance updates" aria-label="Mises à jour">
    <div>
      <strong>CloudVPN {installed}{!client.tunnel && ' · Préversion sans VPN'}</strong>
      <p role="status" className="muted">{labels[status]}</p>
    </div>
    {status === 'available' ? <button className="primary" onClick={client.downloadUpdate}>Télécharger</button>
      : status === 'ready' ? <button className="primary" onClick={client.installUpdate}>Installer la mise à jour</button>
      : status === 'downloading' ? <progress aria-label="Téléchargement" max="100" value={progress ?? undefined}/>
      : <button disabled={status === 'checking' || status === 'installing'} onClick={client.checkUpdate}>
        Rechercher des mises à jour</button>}
    {error && <p className="error" role="alert">{error}</p>}
  </section>;
}

export function UpdateHint({state, onClick}) {
  if (!['available', 'downloading', 'ready'].includes(state.status)) return null;
  return <button className="update-hint" onClick={onClick}>
    <ArrowDownCircle size={16}/> {state.status === 'ready' ? 'Installer' :
      state.status === 'downloading' ? 'Téléchargement…' : 'Mise à jour'} {state.version}
  </button>;
}
