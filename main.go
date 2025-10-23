package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"sync"
	"time"
)

// Estructura para una instancia de base de datos
type DBInstance struct {
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	Status       string    `json:"status"`
	IP           string    `json:"ip"`
	Port         int       `json:"port"`
	CreatedAt    time.Time `json:"created_at"`
	VMName       string    `json:"vm_name"`
	SSHPort      int       `json:"ssh_port"`
	RootPassword string    `json:"root_password"`
}

// LogEntry para el registro de actividades
type LogEntry struct {
	Timestamp time.Time `json:"timestamp"`
	Action    string    `json:"action"`
	Details   string    `json:"details"`
	Status    string    `json:"status"`
}

// Configuración del servicio
type Config struct {
	TemplateName string
	TemplateUser string
	SSHKeyPath   string
	BaseIP       string
	StartingPort int
	LogFile      string
}

var (
	instances     = make(map[string]*DBInstance)
	instanceMutex sync.RWMutex
	logs          []LogEntry
	logMutex      sync.RWMutex
	config        Config
	nextPort      = 3306
	nextSSHPort   = 2222
)

func init() {
	// Configuración inicial
	config = Config{
		TemplateName: "MariaDB-Template-JA",
		TemplateUser: "dbadmin",
		SSHKeyPath:   "C:/Users/jacoh/.ssh/mariadb_key",
		BaseIP:       "192.168.1",
		StartingPort: 3306,
		LogFile:      "logs/dbaas.log",
	}

	// Crear directorio de logs si no existe
	os.MkdirAll("logs", 0755)

	// Cargar instancias existentes
	loadInstances()
	addLog("Sistema", "Servicio DBaaS iniciado", "success")
}

func main() {
	// Rutas de la API
	http.HandleFunc("/", homeHandler)
	http.HandleFunc("/api/instances", instancesHandler)
	http.HandleFunc("/api/instances/create", createInstanceHandler)
	http.HandleFunc("/api/instances/delete", deleteInstanceHandler)
	http.HandleFunc("/api/logs", logsHandler)
	http.HandleFunc("/api/instance/start", startInstanceHandler)
	http.HandleFunc("/api/instance/stop", stopInstanceHandler)
	http.HandleFunc("/api/template/diagnose", diagnoseTemplateHandler)

	// Archivos estáticos
	http.Handle("/static/", http.StripPrefix("/static/", http.FileServer(http.Dir("static"))))

	port := ":8080"
	fmt.Printf("🚀 Servidor DBaaS iniciado en http://localhost%s\n", port)
	addLog("Sistema", "Servidor web iniciado en puerto 8080", "success")

	log.Fatal(http.ListenAndServe(port, nil))
}

// Handler para la página principal
func homeHandler(w http.ResponseWriter, r *http.Request) {
	http.ServeFile(w, r, "templates/index.html")
}

// Handler para listar instancias
func instancesHandler(w http.ResponseWriter, r *http.Request) {
	instanceMutex.RLock()
	defer instanceMutex.RUnlock()

	instanceList := make([]*DBInstance, 0, len(instances))
	for _, inst := range instances {
		// Actualizar estado real de la VM
		inst.Status = getVMStatus(inst.VMName)
		instanceList = append(instanceList, inst)
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(instanceList)
}

// Handler para crear nueva instancia
func createInstanceHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		Name string `json:"name"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Error al parsear JSON", http.StatusBadRequest)
		return
	}

	if req.Name == "" {
		http.Error(w, "El nombre es requerido", http.StatusBadRequest)
		return
	}

	// Crear instancia en segundo plano
	go func() {
		instance, err := createInstance(req.Name)
		if err != nil {
			addLog("Error", fmt.Sprintf("Error al crear instancia %s: %v", req.Name, err), "error")
			return
		}

		instanceMutex.Lock()
		instances[instance.ID] = instance
		instanceMutex.Unlock()

		saveInstances()
		addLog("Crear Instancia", fmt.Sprintf("Instancia %s creada exitosamente (IP: %s)", req.Name, instance.IP), "success")
	}()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status":  "creating",
		"message": "Instancia en proceso de creación",
	})
}

// Handler para eliminar instancia
func deleteInstanceHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		ID string `json:"id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Error al parsear JSON", http.StatusBadRequest)
		return
	}

	instanceMutex.Lock()
	instance, exists := instances[req.ID]
	if !exists {
		instanceMutex.Unlock()
		http.Error(w, "Instancia no encontrada", http.StatusNotFound)
		return
	}
	delete(instances, req.ID)
	instanceMutex.Unlock()

	// Eliminar VM
	go func() {
		if err := deleteInstance(instance); err != nil {
			addLog("Error", fmt.Sprintf("Error al eliminar instancia %s: %v", instance.Name, err), "error")
			return
		}
		addLog("Eliminar Instancia", fmt.Sprintf("Instancia %s eliminada exitosamente", instance.Name), "success")
		saveInstances()
	}()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{
		"status":  "deleting",
		"message": "Instancia en proceso de eliminación",
	})
}

// Handler para iniciar instancia
func startInstanceHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		ID string `json:"id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Error al parsear JSON", http.StatusBadRequest)
		return
	}

	instanceMutex.RLock()
	instance, exists := instances[req.ID]
	instanceMutex.RUnlock()

	if !exists {
		http.Error(w, "Instancia no encontrada", http.StatusNotFound)
		return
	}

	cmd := exec.Command("VBoxManage", "startvm", instance.VMName, "--type", "headless")
	if err := cmd.Run(); err != nil {
		addLog("Error", fmt.Sprintf("Error al iniciar instancia %s", instance.Name), "error")
		http.Error(w, "Error al iniciar instancia", http.StatusInternalServerError)
		return
	}

	addLog("Iniciar Instancia", fmt.Sprintf("Instancia %s iniciada", instance.Name), "success")

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "started"})
}

// Handler para detener instancia
func stopInstanceHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		http.Error(w, "Método no permitido", http.StatusMethodNotAllowed)
		return
	}

	var req struct {
		ID string `json:"id"`
	}

	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		http.Error(w, "Error al parsear JSON", http.StatusBadRequest)
		return
	}

	instanceMutex.RLock()
	instance, exists := instances[req.ID]
	instanceMutex.RUnlock()

	if !exists {
		http.Error(w, "Instancia no encontrada", http.StatusNotFound)
		return
	}

	cmd := exec.Command("VBoxManage", "controlvm", instance.VMName, "acpipowerbutton")
	if err := cmd.Run(); err != nil {
		http.Error(w, "Error al detener instancia", http.StatusInternalServerError)
		return
	}

	addLog("Detener Instancia", fmt.Sprintf("Instancia %s detenida", instance.Name), "success")

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]string{"status": "stopped"})
}

// Handler para logs
func logsHandler(w http.ResponseWriter, r *http.Request) {
	logMutex.RLock()
	defer logMutex.RUnlock()

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(logs)
}

// Crear nueva instancia de base de datos
func createInstance(name string) (*DBInstance, error) {
	timestamp := time.Now().Unix()
	vmName := fmt.Sprintf("MariaDB-Instance-%s-%d", name, timestamp)
	instanceID := fmt.Sprintf("db-%d", timestamp)

	// 1. Clonar la VM desde la plantilla usando snapshot
	addLog("Crear Instancia", fmt.Sprintf("Clonando plantilla para %s...", name), "info")

	// Primero verificar que la plantilla no esté ejecutándose
	templateStatus := getVMStatus(config.TemplateName)
	if templateStatus == "running" {
		return nil, fmt.Errorf("la plantilla '%s' está en ejecución. Detenla antes de crear instancias", config.TemplateName)
	}

	// Clonar usando modo linked (más rápido y usa menos espacio)
	cloneCmd := exec.Command("VBoxManage", "clonevm", config.TemplateName,
		"--name", vmName,
		"--register",
		"--snapshot", "current",
		"--options", "link")

	if _, err := cloneCmd.CombinedOutput(); err != nil {
		// Si falla con snapshot, intentar clonación completa
		addLog("Crear Instancia", "Intento de clonación linked falló, intentando clonación completa...", "info")

		cloneCmd = exec.Command("VBoxManage", "clonevm", config.TemplateName,
			"--name", vmName,
			"--register")

		if output, err := cloneCmd.CombinedOutput(); err != nil {
			return nil, fmt.Errorf("error al clonar VM: %v - %s", err, string(output))
		}
	}

	// 1.5 REGENERAR MAC ADDRESS para evitar conflictos de IP
	addLog("Crear Instancia", fmt.Sprintf("Regenerando MAC address para %s...", name), "info")
	regenMacCmd := exec.Command("VBoxManage", "modifyvm", vmName,
		"--macaddress1", "auto")
	if err := regenMacCmd.Run(); err != nil {
		exec.Command("VBoxManage", "unregistervm", vmName, "--delete").Run()
		return nil, fmt.Errorf("error al regenerar MAC address: %v", err)
	}

	// 2. Configurar red en modo bridged
	configNetCmd := exec.Command("VBoxManage", "modifyvm", vmName,
		"--nic1", "bridged",
		"--bridgeadapter1", getBridgeAdapter())

	if err := configNetCmd.Run(); err != nil {
		exec.Command("VBoxManage", "unregistervm", vmName, "--delete").Run()
		return nil, fmt.Errorf("error al configurar red: %v", err)
	}

	// 3. Iniciar la VM
	addLog("Crear Instancia", fmt.Sprintf("Iniciando VM %s...", name), "info")
	startCmd := exec.Command("VBoxManage", "startvm", vmName, "--type", "headless")
	if err := startCmd.Run(); err != nil {
		exec.Command("VBoxManage", "unregistervm", vmName, "--delete").Run()
		return nil, fmt.Errorf("error al iniciar VM: %v", err)
	}

	// 4. Esperar a que la VM obtenga IP (tiempo extendido a 3 minutos)
	addLog("Crear Instancia", fmt.Sprintf("Esperando asignación de IP para %s (esto puede tomar 2-3 minutos)...", name), "info")

	// Obtener MAC address para método alternativo
	macAddr := getVMMacAddress(vmName)
	if macAddr != "" {
		addLog("Crear Instancia", fmt.Sprintf("Nueva MAC address: %s", macAddr), "info")
	}

	var ip string
	maxAttempts := 90 // 90 intentos x 2 segundos = 3 minutos
	for i := 0; i < maxAttempts; i++ {
		time.Sleep(2 * time.Second)
		ip = getVMIP(vmName)
		if ip != "" && ip != "192.168.1.6" { // Ignorar IP de la plantilla
			addLog("Crear Instancia", fmt.Sprintf("IP obtenida: %s (intento %d/%d)", ip, i+1, maxAttempts), "info")
			break
		}
		// Log cada 30 segundos para mostrar progreso
		if i > 0 && i%15 == 0 {
			addLog("Crear Instancia", fmt.Sprintf("Aún esperando IP... (%d segundos)", i*2), "info")
		}
	}

	if ip == "" || ip == "192.168.1.6" {
		addLog("Crear Instancia", "No se obtuvo IP única, limpiando VM...", "error")
		addLog("Error", "Verifica que DHCP tenga suficientes IPs disponibles en tu red", "error")
		exec.Command("VBoxManage", "controlvm", vmName, "poweroff").Run()
		time.Sleep(2 * time.Second)
		exec.Command("VBoxManage", "unregistervm", vmName, "--delete").Run()
		return nil, fmt.Errorf("no se pudo obtener IP única de la VM después de 3 minutos")
	}

	// 5. Esperar a que SSH esté disponible (tiempo extendido)
	addLog("Crear Instancia", fmt.Sprintf("Esperando SSH en %s...", ip), "info")
	if !waitForSSH(ip, 180) { // 3 minutos para SSH
		exec.Command("VBoxManage", "controlvm", vmName, "poweroff").Run()
		time.Sleep(2 * time.Second)
		exec.Command("VBoxManage", "unregistervm", vmName, "--delete").Run()
		return nil, fmt.Errorf("SSH no disponible en la VM después de 3 minutos")
	}

	// 6. Configurar hostname único
	addLog("Crear Instancia", "Configurando hostname...", "info")
	configureHostname(ip, vmName)

	// asignar puertos únicos de forma segura
	instanceMutex.Lock()
	port := nextPort
	sshPort := nextSSHPort
	nextPort++
	nextSSHPort++
	instanceMutex.Unlock()

	instance := &DBInstance{
		ID:           instanceID,
		Name:         name,
		Status:       "running",
		IP:           ip,
		Port:         port,
		CreatedAt:    time.Now(),
		VMName:       vmName,
		SSHPort:      sshPort,
		RootPassword: "admin123",
	}

	return instance, nil
}

// Eliminar instancia
func deleteInstance(instance *DBInstance) error {
	// Apagar la VM
	stopCmd := exec.Command("VBoxManage", "controlvm", instance.VMName, "poweroff")
	stopCmd.Run()

	// Esperar un momento
	time.Sleep(3 * time.Second)

	// Eliminar la VM y sus archivos
	deleteCmd := exec.Command("VBoxManage", "unregistervm", instance.VMName, "--delete")
	if output, err := deleteCmd.CombinedOutput(); err != nil {
		return fmt.Errorf("error al eliminar VM: %v - %s", err, string(output))
	}

	return nil
}

// Obtener estado de la VM
func getVMStatus(vmName string) string {
	cmd := exec.Command("VBoxManage", "showvminfo", vmName, "--machinereadable")
	output, err := cmd.Output()
	if err != nil {
		return "unknown"
	}

	outputStr := string(output)
	if strings.Contains(outputStr, `VMState="running"`) {
		return "running"
	} else if strings.Contains(outputStr, `VMState="poweroff"`) {
		return "stopped"
	}

	return "unknown"
}

// Obtener IP de la VM
func getVMIP(vmName string) string {
	// Método 1: Intentar obtener IP desde Guest Properties
	cmd := exec.Command("VBoxManage", "guestproperty", "get", vmName, "/VirtualBox/GuestInfo/Net/0/V4/IP")
	output, err := cmd.Output()
	if err == nil {
		outputStr := strings.TrimSpace(string(output))
		parts := strings.Split(outputStr, "Value: ")
		if len(parts) >= 2 {
			ip := strings.TrimSpace(parts[1])
			if ip != "No value set!" && ip != "" && ip != "0.0.0.0" {
				return ip
			}
		}
	}

	// Método 2: Intentar enumerar todas las interfaces de red
	for i := 0; i < 4; i++ {
		cmd = exec.Command("VBoxManage", "guestproperty", "get", vmName,
			fmt.Sprintf("/VirtualBox/GuestInfo/Net/%d/V4/IP", i))
		output, err = cmd.Output()
		if err == nil {
			outputStr := strings.TrimSpace(string(output))
			parts := strings.Split(outputStr, "Value: ")
			if len(parts) >= 2 {
				ip := strings.TrimSpace(parts[1])
				if ip != "No value set!" && ip != "" && ip != "0.0.0.0" &&
					!strings.HasPrefix(ip, "127.") {
					return ip
				}
			}
		}
	}

	// Método 3: Usar ARP para encontrar IP por MAC address (para cuando Guest Additions no funciona)
	macAddr := getVMMacAddress(vmName)
	if macAddr != "" {
		ip := getIPFromMAC(macAddr)
		if ip != "" {
			return ip
		}
	}

	return ""
}

// Obtener dirección MAC de la VM
func getVMMacAddress(vmName string) string {
	cmd := exec.Command("VBoxManage", "showvminfo", vmName, "--machinereadable")
	output, err := cmd.Output()
	if err != nil {
		return ""
	}

	lines := strings.Split(string(output), "\n")
	for _, line := range lines {
		if strings.HasPrefix(line, "macaddress1=") {
			mac := strings.Trim(strings.TrimPrefix(line, "macaddress1="), "\"")
			// Formatear MAC: 080027ABC123 -> 08:00:27:AB:C1:23
			if len(mac) == 12 {
				formatted := ""
				for i := 0; i < len(mac); i += 2 {
					if i > 0 {
						formatted += ":"
					}
					formatted += mac[i : i+2]
				}
				return strings.ToLower(formatted)
			}
			return strings.ToLower(mac)
		}
	}
	return ""
}

// Obtener IP desde dirección MAC usando ARP
func getIPFromMAC(macAddr string) string {
	if runtime.GOOS == "windows" {
		cmd := exec.Command("arp", "-a")
		output, err := cmd.Output()
		if err != nil {
			return ""
		}

		// Normalizar MAC para comparación (remover guiones y dos puntos)
		normalizedMAC := strings.ReplaceAll(strings.ReplaceAll(macAddr, ":", ""), "-", "")

		lines := strings.Split(string(output), "\n")
		for _, line := range lines {
			line = strings.TrimSpace(line)
			// Formato: 192.168.1.100    08-00-27-ab-c1-23     dinámico
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				ip := parts[0]
				mac := strings.ReplaceAll(strings.ReplaceAll(parts[1], ":", ""), "-", "")
				if strings.EqualFold(mac, normalizedMAC) {
					// Validar que sea una IP válida
					if strings.Count(ip, ".") == 3 && !strings.HasPrefix(ip, "127.") {
						return ip
					}
				}
			}
		}
	} else {
		// Para Linux/Mac
		cmd := exec.Command("arp", "-n")
		output, err := cmd.Output()
		if err != nil {
			return ""
		}

		lines := strings.Split(string(output), "\n")
		for _, line := range lines {
			if strings.Contains(strings.ToLower(line), strings.ToLower(macAddr)) {
				parts := strings.Fields(line)
				if len(parts) >= 1 {
					ip := parts[0]
					if strings.Count(ip, ".") == 3 && !strings.HasPrefix(ip, "127.") {
						return ip
					}
				}
			}
		}
	}

	return ""
}

// Obtener adaptador de red bridge
func getBridgeAdapter() string {
	// Intentar detectar el adaptador principal
	cmd := exec.Command("VBoxManage", "list", "bridgedifs")
	output, err := cmd.Output()
	if err != nil {
		// Fallback basado en el sistema operativo
		switch runtime.GOOS {
		case "windows":
			return "Ethernet"
		case "darwin":
			return "en0"
		default:
			return "eth0"
		}
	}

	lines := strings.Split(string(output), "\n")
	for _, line := range lines {
		if strings.HasPrefix(line, "Name:") {
			name := strings.TrimSpace(strings.TrimPrefix(line, "Name:"))
			if name != "" {
				return name
			}
		}
	}

	// Fallback si no se detectó nada
	switch runtime.GOOS {
	case "windows":
		return "Ethernet"
	case "darwin":
		return "en0"
	default:
		return "eth0"
	}
}

// Esperar a que SSH esté disponible
func waitForSSH(ip string, timeoutSeconds int) bool {
	addLog("Crear Instancia", fmt.Sprintf("Verificando disponibilidad de SSH en %s...", ip), "info")
	for i := 0; i < timeoutSeconds; i++ {
		cmd := exec.Command("ssh", "-i", config.SSHKeyPath,
			"-o", "StrictHostKeyChecking=no",
			"-o", "ConnectTimeout=2",
			"-o", "BatchMode=yes",
			fmt.Sprintf("%s@%s", config.TemplateUser, ip),
			"echo ok")

		if err := cmd.Run(); err == nil {
			addLog("Crear Instancia", fmt.Sprintf("SSH disponible después de %d segundos", i), "info")
			return true
		}

		// Log cada 30 segundos
		if i > 0 && i%30 == 0 {
			addLog("Crear Instancia", fmt.Sprintf("Esperando SSH... (%d segundos)", i), "info")
		}

		time.Sleep(1 * time.Second)
	}
	return false
}

// Configurar hostname único en la VM
func configureHostname(ip, vmName string) {
	hostname := strings.ToLower(vmName)
	cmd := exec.Command("ssh", "-i", config.SSHKeyPath,
		"-o", "StrictHostKeyChecking=no",
		fmt.Sprintf("%s@%s", config.TemplateUser, ip),
		fmt.Sprintf("sudo hostnamectl set-hostname %s", hostname))
	cmd.Run()
}

// Agregar entrada al log
func addLog(action, details, status string) {
	logMutex.Lock()
	defer logMutex.Unlock()

	entry := LogEntry{
		Timestamp: time.Now(),
		Action:    action,
		Details:   details,
		Status:    status,
	}

	logs = append([]LogEntry{entry}, logs...)

	// Mantener solo los últimos 100 logs
	if len(logs) > 100 {
		logs = logs[:100]
	}

	// Escribir en archivo
	logFile, err := os.OpenFile(config.LogFile, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err == nil {
		defer logFile.Close()
		logLine := fmt.Sprintf("[%s] %s - %s (%s)\n",
			entry.Timestamp.Format("2006-01-02 15:04:05"),
			entry.Action, entry.Details, entry.Status)
		logFile.WriteString(logLine)
	}
}

// Guardar instancias en archivo
func saveInstances() {
	instanceMutex.RLock()
	defer instanceMutex.RUnlock()

	data, err := json.MarshalIndent(instances, "", "  ")
	if err != nil {
		addLog("Error", fmt.Sprintf("Error al serializar instancias: %v", err), "error")
		return
	}

	if err := os.WriteFile("instances.json", data, 0644); err != nil {
		addLog("Error", fmt.Sprintf("Error al guardar instancias: %v", err), "error")
	}
}

// Cargar instancias desde archivo
func loadInstances() {
	data, err := os.ReadFile("instances.json")
	if err != nil {
		// No existe archivo: inicializar mapa vacío
		instanceMutex.Lock()
		instances = make(map[string]*DBInstance)
		instanceMutex.Unlock()
		return
	}

	var loaded map[string]*DBInstance
	if err := json.Unmarshal(data, &loaded); err != nil {
		// Si hay error al parsear, inicializar mapa vacío
		instanceMutex.Lock()
		instances = make(map[string]*DBInstance)
		instanceMutex.Unlock()
		return
	}

	// Asignar y actualizar estados y contadores de puerto
	instanceMutex.Lock()
	instances = loaded
	maxPort := config.StartingPort
	if maxPort < 3306 {
		maxPort = 3306
	}
	maxSSH := nextSSHPort
	if maxSSH < 2222 {
		maxSSH = 2222
	}
	for _, inst := range instances {
		// Actualizar estado real de la VM
		inst.Status = getVMStatus(inst.VMName)
		if inst.Port >= maxPort {
			maxPort = inst.Port + 1
		}
		if inst.SSHPort >= maxSSH {
			maxSSH = inst.SSHPort + 1
		}
	}
	nextPort = maxPort
	nextSSHPort = maxSSH
	instanceMutex.Unlock()
}

// Handler para diagnosticar plantilla
func diagnoseTemplateHandler(w http.ResponseWriter, r *http.Request) {
	result := make(map[string]interface{})

	// 1. Verificar si existe la plantilla
	cmd := exec.Command("VBoxManage", "showvminfo", config.TemplateName, "--machinereadable")
	output, err := cmd.Output()
	if err != nil {
		result["template_exists"] = false
		result["error"] = "Plantilla no encontrada"
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(result)
		return
	}
	result["template_exists"] = true

	// 2. Verificar estado
	result["template_status"] = getVMStatus(config.TemplateName)

	// 3. Verificar Guest Additions
	outputStr := string(output)
	hasGuestAdditions := strings.Contains(outputStr, "GuestAdditionsVersion")
	result["guest_additions"] = hasGuestAdditions

	// 4. Verificar configuración de red
	lines := strings.Split(outputStr, "\n")
	for _, line := range lines {
		if strings.HasPrefix(line, "nic1=") {
			result["network_type"] = strings.Trim(strings.TrimPrefix(line, "nic1="), "\"")
		}
		if strings.HasPrefix(line, "bridgeadapter1=") {
			result["bridge_adapter"] = strings.Trim(strings.TrimPrefix(line, "bridgeadapter1="), "\"")
		}
	}

	// 5. Listar adaptadores bridge disponibles
	bridgeCmd := exec.Command("VBoxManage", "list", "bridgedifs")
	bridgeOutput, _ := bridgeCmd.Output()
	bridges := []string{}
	for _, line := range strings.Split(string(bridgeOutput), "\n") {
		if strings.HasPrefix(line, "Name:") {
			name := strings.TrimSpace(strings.TrimPrefix(line, "Name:"))
			if name != "" {
				bridges = append(bridges, name)
			}
		}
	}
	result["available_bridges"] = bridges

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(result)
}
