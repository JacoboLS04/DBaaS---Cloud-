// Estado global
let currentAction = null;
let currentInstanceId = null;
let refreshInterval = null;

// Inicialización
document.addEventListener('DOMContentLoaded', function() {
    refreshInstances();
    startAutoRefresh();
});

// Auto-refresh cada 5 segundos
function startAutoRefresh() {
    refreshInterval = setInterval(() => {
        refreshInstances(true); // Silent refresh
    }, 5000);
}

// Refrescar lista de instancias
async function refreshInstances(silent = false) {
    if (!silent) {
        document.getElementById('instancesList').innerHTML = '<div class="loading">Cargando instancias...</div>';
    }
    
    try {
        const response = await fetch('/api/instances');
        const instances = await response.json();
        
        displayInstances(instances);
    } catch (error) {
        console.error('Error al cargar instancias:', error);
        if (!silent) {
            document.getElementById('instancesList').innerHTML = 
                '<div class="empty-state"><div class="empty-state-icon">⚠️</div><p>Error al cargar las instancias</p></div>';
        }
    }
}

// Mostrar instancias
function displayInstances(instances) {
    const container = document.getElementById('instancesList');
    
    if (instances.length === 0) {
        container.innerHTML = `
            <div class="empty-state">
                <div class="empty-state-icon">🗄️</div>
                <p>No hay instancias creadas</p>
                <p style="font-size: 0.9rem; margin-top: 10px;">Crea tu primera instancia usando el panel de control</p>
            </div>
        `;
        return;
    }
    
    container.innerHTML = instances.map(instance => `
        <div class="instance-card">
            <div class="instance-header">
                <div class="instance-name">${escapeHtml(instance.name)}</div>
                <div class="instance-status status-${instance.status}">
                    ${getStatusIcon(instance.status)} ${getStatusText(instance.status)}
                </div>
            </div>
            
            <div class="instance-info">
                <div class="info-item">
                    <div class="info-label">🌐 Dirección IP</div>
                    <div class="info-value">${instance.ip}</div>
                </div>
                <div class="info-item">
                    <div class="info-label">🔌 Puerto</div>
                    <div class="info-value">${instance.port}</div>
                </div>
                <div class="info-item">
                    <div class="info-label">🆔 ID</div>
                    <div class="info-value">${instance.id}</div>
                </div>
                <div class="info-item">
                    <div class="info-label">📅 Creada</div>
                    <div class="info-value">${formatDate(instance.created_at)}</div>
                </div>
                <div class="info-item">
                    <div class="info-label">🖥️ Máquina Virtual</div>
                    <div class="info-value" style="font-size: 0.85rem;">${instance.vm_name}</div>
                </div>
                <div class="info-item">
                    <div class="info-label">🔑 Contraseña Root</div>
                    <div class="info-value">${instance.root_password}</div>
                </div>
            </div>
            
            <div class="instance-actions">
                ${instance.status === 'running' ? `
                    <button onclick="stopInstance('${instance.id}')" class="btn btn-warning">
                        ⏸️ Detener
                    </button>
                ` : ''}
                ${instance.status === 'stopped' ? `
                    <button onclick="startInstance('${instance.id}')" class="btn btn-success">
                        ▶️ Iniciar
                    </button>
                ` : ''}
                <button onclick="showConnectionInfo('${instance.id}')" class="btn btn-secondary">
                    📡 Info Conexión
                </button>
                <button onclick="confirmDelete('${instance.id}', '${escapeHtml(instance.name)}')" class="btn btn-danger">
                    🗑️ Eliminar
                </button>
            </div>
        </div>
    `).join('');
}

// Crear nueva instancia
async function createInstance() {
    const nameInput = document.getElementById('instanceName');
    const name = nameInput.value.trim();
    
    if (!name) {
        showToast('Por favor ingresa un nombre para la instancia', 'error');
        return;
    }
    
    // Validar nombre
    if (!/^[a-zA-Z0-9-_]+$/.test(name)) {
        showToast('El nombre solo puede contener letras, números, guiones y guiones bajos', 'error');
        return;
    }
    
    try {
        const response = await fetch('/api/instances/create', {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json'
            },
            body: JSON.stringify({ name })
        });
        
        if (response.ok) {
            showToast(`✨ Creando instancia "${name}"... Este proceso puede tomar 1-2 minutos`, 'success');
            nameInput.value = '';
            
            // Refrescar después de unos segundos
            setTimeout(() => {
                refreshInstances();
            }, 2000);
        } else {
            const error = await response.text();
            showToast(`Error: ${error}`, 'error');
        }
    } catch (error) {
        console.error('Error:', error);
        showToast('Error al crear la instancia', 'error');
    }
}

// Confirmar eliminación
function confirmDelete(id, name) {
    currentAction = 'delete';
    currentInstanceId = id;
    
    document.getElementById('confirmMessage').textContent = 
        `¿Estás seguro de que deseas eliminar la instancia "${name}"? Esta acción no se puede deshacer.`;
    document.getElementById('confirmModal').classList.remove('hidden');
}

// Confirmar acción
async function confirmAction() {
    document.getElementById('confirmModal').classList.add('hidden');
    
    if (currentAction === 'delete' && currentInstanceId) {
        await deleteInstance(currentInstanceId);
    }
    
    currentAction = null;
    currentInstanceId = null;
}

// Cancelar acción
function cancelAction() {
    document.getElementById('confirmModal').classList.add('hidden');
    currentAction = null;
    currentInstanceId = null;
}

// Eliminar instancia
async function deleteInstance(id) {
    try {
        const response = await fetch('/api/instances/delete', {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json'
            },
            body: JSON.stringify({ id })
        });
        
        if (response.ok) {
            showToast('🗑️ Eliminando instancia...', 'info');
            refreshInstances();
        } else {
            showToast('Error al eliminar la instancia', 'error');
        }
    } catch (error) {
        console.error('Error:', error);
        showToast('Error al eliminar la instancia', 'error');
    }
}

// Iniciar instancia
async function startInstance(id) {
    try {
        const response = await fetch('/api/instance/start', {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json'
            },
            body: JSON.stringify({ id })
        });
        
        if (response.ok) {
            showToast('▶️ Iniciando instancia...', 'success');
            setTimeout(() => refreshInstances(), 2000);
        } else {
            showToast('Error al iniciar la instancia', 'error');
        }
    } catch (error) {
        console.error('Error:', error);
        showToast('Error al iniciar la instancia', 'error');
    }
}

// Detener instancia
async function stopInstance(id) {
    try {
        const response = await fetch('/api/instance/stop', {
            method: 'POST',
            headers: {
                'Content-Type': 'application/json'
            },
            body: JSON.stringify({ id })
        });
        
        if (response.ok) {
            showToast('⏸️ Deteniendo instancia...', 'info');
            setTimeout(() => refreshInstances(), 2000);
        } else {
            showToast('Error al detener la instancia', 'error');
        }
    } catch (error) {
        console.error('Error:', error);
        showToast('Error al detener la instancia', 'error');
    }
}

// Mostrar información de conexión
function showConnectionInfo(id) {
    const instances = Array.from(document.querySelectorAll('.instance-card')).map(card => {
        const idElement = card.querySelector('.info-value');
        return {
            id: idElement ? idElement.textContent : '',
            ip: card.querySelectorAll('.info-value')[0]?.textContent,
            port: card.querySelectorAll('.info-value')[1]?.textContent,
            password: card.querySelectorAll('.info-value')[5]?.textContent
        };
    }).find(inst => inst.id === id);
    
    if (!instances) return;
    
    const info = `
📡 Información de Conexión:

🌐 Host: ${instances.ip}
🔌 Puerto: ${instances.port}
👤 Usuario: root
🔑 Contraseña: ${instances.password}

💻 Comando MySQL CLI:
mysql -h ${instances.ip} -P ${instances.port} -u root -p

🔧 MySQL Workbench:
- Connection Name: Instancia-${id}
- Hostname: ${instances.ip}
- Port: ${instances.port}
- Username: root
- Password: ${instances.password}

🔐 SSH:
ssh -i ~/.ssh/mariadb_key dbadmin@${instances.ip}
    `;
    
    alert(info);
}

// Toggle logs panel
function toggleLogs() {
    const logsPanel = document.getElementById('logsPanel');
    logsPanel.classList.toggle('hidden');
    
    if (!logsPanel.classList.contains('hidden')) {
        loadLogs();
    }
}

// Cargar logs
async function loadLogs() {
    const logsList = document.getElementById('logsList');
    logsList.innerHTML = '<div class="loading">Cargando logs...</div>';
    
    try {
        const response = await fetch('/api/logs');
        const logs = await response.json();
        
        if (logs.length === 0) {
            logsList.innerHTML = '<div class="empty-state"><p>No hay logs disponibles</p></div>';
            return;
        }
        
        logsList.innerHTML = logs.map(log => `
            <div class="log-entry log-${log.status}">
                <div class="log-header">
                    <div class="log-action">${escapeHtml(log.action)}</div>
                    <div class="log-time">${formatDateTime(log.timestamp)}</div>
                </div>
                <div class="log-details">${escapeHtml(log.details)}</div>
            </div>
        `).join('');
    } catch (error) {
        console.error('Error al cargar logs:', error);
        logsList.innerHTML = '<div class="empty-state"><p>Error al cargar logs</p></div>';
    }
}

// Mostrar toast
function showToast(message, type = 'info') {
    const toast = document.getElementById('toast');
    toast.textContent = message;
    toast.className = `toast toast-${type}`;
    
    setTimeout(() => {
        toast.classList.add('hidden');
    }, 4000);
}

// Utilidades
function getStatusIcon(status) {
    const icons = {
        'running': '🟢',
        'stopped': '🔴',
        'creating': '🟡',
        'unknown': '⚪'
    };
    return icons[status] || icons.unknown;
}

function getStatusText(status) {
    const texts = {
        'running': 'Ejecutando',
        'stopped': 'Detenida',
        'creating': 'Creando',
        'unknown': 'Desconocido'
    };
    return texts[status] || texts.unknown;
}

function formatDate(dateString) {
    const date = new Date(dateString);
    return date.toLocaleDateString('es-ES', {
        year: 'numeric',
        month: 'short',
        day: 'numeric'
    });
}

function formatDateTime(dateString) {
    const date = new Date(dateString);
    return date.toLocaleString('es-ES', {
        year: 'numeric',
        month: 'short',
        day: 'numeric',
        hour: '2-digit',
        minute: '2-digit'
    });
}

function escapeHtml(text) {
    const div = document.createElement('div');
    div.textContent = text;
    return div.innerHTML;
}

// Permitir crear instancia con Enter
document.addEventListener('DOMContentLoaded', function() {
    const input = document.getElementById('instanceName');
    if (input) {
        input.addEventListener('keypress', function(e) {
            if (e.key === 'Enter') {
                createInstance();
            }
        });
    }
});