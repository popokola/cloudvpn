const statuses = {
  'awaiting-enrollment': ['En attente de la commande SSH', 'busy'],
  creating: ['Création en cours', 'busy'],
  'profile-ready': ['Profil disponible', 'ok'],
  'waiting-handshake': ['En attente de WireGuard', 'busy'],
  connected: ['VPN connecté', 'ok'],
  deleting: ['Suppression en cours', 'busy'],
  'create-rejected': ['Création refusée', 'error'],
  'cleanup-error': ['Suppression à confirmer', 'error'],
  error: ['Erreur de connexion', 'error']
};

export function vpnStatus(session) {
  if (session.attached && session.status === 'deleting') return ['Détachement en cours', 'busy'];
  if (session.attached && session.status === 'cleanup-error') return ['Détachement à confirmer', 'error'];
  if (session.shared && session.status === 'profile-ready') {
    if (session.shared.ready) return ['Prêt', 'ok'];
    if (session.shared.phase === 'agent-offline') return ['Agent déconnecté', 'error'];
    if (session.shared.phase === 'agent-timeout') return ['Agent injoignable', 'error'];
    return ['Initialisation de WireGuard', 'busy'];
  }
  if (session.shared?.phase === 'waiting-ip' && session.status === 'creating') {
    return ['En attente d’une IP', 'busy'];
  }
  return statuses[session.status] || [session.status, ''];
}
