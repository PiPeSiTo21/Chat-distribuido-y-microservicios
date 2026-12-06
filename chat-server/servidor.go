package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/gorilla/websocket"
	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/redis/go-redis/v9"

	"unichat/interno/evento"
	"unichat/interno/rabbit"
)

const (
	ttlPresencia     = 30 * time.Second
	ttlEscribiendo   = 3 * time.Second
	canalEscribiendo = "chat:escribiendo"
	canalPresencia   = "chat:presencia"
	canalExpiracion  = "__keyevent@0__:expired"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	// La vista y el handshake pasan por HAProxy, en el mismo origen.
	CheckOrigin: func(r *http.Request) bool { return true },
}

// Servidor es una instancia del chat: WebSocket local, pub/sub en Redis
// y publicación durable en RabbitMQ.
type Servidor struct {
	instancia string
	rdb       *redis.Client
	ps        *redis.PubSub
	usuarios  usuariosRemotos
	salas     salasRemotas

	rabbitMu sync.Mutex
	canal    *amqp.Channel

	mu         sync.RWMutex
	conexiones map[*conexion]struct{}

	subMu sync.Mutex
	subs  map[string]int

	rateMu       sync.Mutex
	ultimoTyping map[string]time.Time
}

type conexion struct {
	srv     *Servidor
	usuario string
	gateway string
	conn    *websocket.Conn
	envio   chan []byte
	envioMu sync.Mutex
	cerrado bool
	una     sync.Once
	salasMu sync.Mutex
	salas   map[int64]string
}

func nuevoServidor(instancia string, rdb *redis.Client, usuarios usuariosRemotos, salas salasRemotas) *Servidor {
	return &Servidor{
		instancia:    instancia,
		rdb:          rdb,
		usuarios:     usuarios,
		salas:        salas,
		conexiones:   map[*conexion]struct{}{},
		subs:         map[string]int{},
		ultimoTyping: map[string]time.Time{},
	}
}

// Iniciar suscribe los canales compartidos y vigila las expiraciones.
func (s *Servidor) Iniciar(ctx context.Context, rabbitURL string) error {
	if err := s.rdb.Ping(ctx).Err(); err != nil {
		return err
	}
	s.ps = s.rdb.Subscribe(ctx, canalExpiracion, canalEscribiendo, canalPresencia)
	go s.leerRedis()
	go s.mantenerRabbit(ctx, rabbitURL)
	go s.vigilarPresencia(ctx)
	log.Printf("[REDIS] canales %s, %s y expiraciones %s", canalEscribiendo, canalPresencia, canalExpiracion)
	return nil
}

func (s *Servidor) servirWS(w http.ResponseWriter, r *http.Request) {
	crudo := strings.TrimSpace(r.URL.Query().Get("usuario"))
	if crudo == "" {
		http.Error(w, "falta el usuario en el handshake", http.StatusBadRequest)
		return
	}
	ctx, cancelar := context.WithTimeout(r.Context(), 4*time.Second)
	nombre, err := s.usuarios.Buscar(ctx, crudo)
	cancelar()
	if err != nil {
		http.Error(w, err.Error(), http.StatusUnauthorized)
		return
	}
	conn, err := upgrader.Upgrade(w, r, nil)
	if err != nil {
		log.Printf("[CHAT] no se pudo abrir WebSocket: %v", err)
		return
	}
	c := &conexion{
		srv: s, usuario: nombre, gateway: r.Header.Get("X-Gateway"),
		conn: conn, envio: make(chan []byte, 64), salas: map[int64]string{},
	}
	s.mu.Lock()
	s.conexiones[c] = struct{}{}
	s.mu.Unlock()

	log.Printf("[CHAT] %s conectado a %s vía %s", nombre, s.instancia, vacio(c.gateway, "directo"))
	go c.escribir()
	c.enviarJSON(map[string]any{
		"tipo": "bienvenida", "usuario": nombre, "instancia": s.instancia, "gateway": c.gateway,
	})
	s.presencia(nombre, true)
	c.leer()
}

func (c *conexion) leer() {
	defer c.cerrar()
	c.conn.SetReadLimit(1 << 16)
	for {
		// El cliente renueva presencia cada 10 s. Si deja de hablar, cerramos
		// el socket; la clave presence:{usuario} la borra Redis al expirar.
		_ = c.conn.SetReadDeadline(time.Now().Add(45 * time.Second))
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			return
		}
		var msg struct {
			Tipo   string `json:"tipo"`
			SalaID int64  `json:"salaId"`
			Texto  string `json:"texto"`
		}
		if json.Unmarshal(data, &msg) != nil {
			continue
		}
		switch msg.Tipo {
		case "unirse":
			c.srv.unirse(c, msg.SalaID)
		case "salir":
			c.srv.salirSala(c, msg.SalaID)
		case "mensaje":
			c.srv.publicarMensaje(c, msg.SalaID, msg.Texto)
		case "escribiendo":
			c.srv.marcarEscribiendo(c, msg.SalaID)
		case "heartbeat":
			c.srv.presencia(c.usuario, false)
		default:
			c.enviarJSON(map[string]any{"tipo": "error", "texto": "tipo de mensaje no reconocido"})
		}
	}
}

func (c *conexion) escribir() {
	defer c.cerrar()
	for raw := range c.envio {
		_ = c.conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
		if err := c.conn.WriteMessage(websocket.TextMessage, raw); err != nil {
			return
		}
	}
}

func (c *conexion) cerrar() {
	c.una.Do(func() {
		c.envioMu.Lock()
		c.cerrado = true
		close(c.envio)
		c.envioMu.Unlock()
		c.srv.quitar(c)
		_ = c.conn.Close()
	})
}

func (c *conexion) enviarJSON(v any) {
	raw, err := json.Marshal(v)
	if err != nil {
		return
	}
	if !c.intentar(raw) {
		c.cerrar()
	}
}

// intentar encola un mensaje. Devuelve false si el cliente ya cerró o no da abasto.
func (c *conexion) intentar(raw []byte) bool {
	c.envioMu.Lock()
	defer c.envioMu.Unlock()
	if c.cerrado {
		return false
	}
	select {
	case c.envio <- append([]byte(nil), raw...):
		return true
	default:
		return false
	}
}

func (c *conexion) estaEn(sala int64) bool {
	c.salasMu.Lock()
	defer c.salasMu.Unlock()
	_, ok := c.salas[sala]
	return ok
}

func (c *conexion) recordar(sala int64, nombre string) {
	c.salasMu.Lock()
	c.salas[sala] = nombre
	c.salasMu.Unlock()
}

func (c *conexion) olvidar(sala int64) (string, bool) {
	c.salasMu.Lock()
	defer c.salasMu.Unlock()
	nombre, ok := c.salas[sala]
	delete(c.salas, sala)
	return nombre, ok
}

func (c *conexion) nombreSala(sala int64) (string, bool) {
	c.salasMu.Lock()
	defer c.salasMu.Unlock()
	nombre, ok := c.salas[sala]
	return nombre, ok
}

func (c *conexion) copiarSalas() []int64 {
	c.salasMu.Lock()
	defer c.salasMu.Unlock()
	ids := make([]int64, 0, len(c.salas))
	for id := range c.salas {
		ids = append(ids, id)
	}
	return ids
}

func (s *Servidor) quitar(c *conexion) {
	s.mu.Lock()
	_, estaba := s.conexiones[c]
	delete(s.conexiones, c)
	s.mu.Unlock()
	if !estaba {
		return
	}
	for _, id := range c.copiarSalas() {
		s.soltarCanal(canalSala(id))
	}
	log.Printf("[PRESENCIA] %s cerró el socket en %s; la clave presence:%s sigue hasta cumplir su TTL de 30s", c.usuario, s.instancia, c.usuario)
}

func (s *Servidor) unirse(c *conexion, salaID int64) {
	ctx, cancelar := context.WithTimeout(context.Background(), 4*time.Second)
	info, err := s.salas.Obtener(ctx, salaID)
	cancelar()
	if err != nil {
		c.enviarJSON(map[string]any{"tipo": "error", "texto": err.Error()})
		return
	}
	if !info.tiene(c.usuario) {
		c.enviarJSON(map[string]any{"tipo": "error", "texto": "primero únete a la sala desde el listado"})
		return
	}
	ya := c.estaEn(salaID)
	c.recordar(salaID, info.Nombre)
	if !ya {
		s.asegurarCanal(canalSala(salaID))
	}
	log.Printf("[CHAT] %s entró a la sala %d %q en %s", c.usuario, salaID, info.Nombre, s.instancia)
	c.enviarJSON(map[string]any{
		"tipo": "unido", "salaId": salaID, "salaNombre": info.Nombre,
		"instancia": s.instancia, "gateway": c.gateway,
	})
	s.enviarQuienesEscriben(c, salaID)
}

func (s *Servidor) salirSala(c *conexion, salaID int64) {
	if _, ok := c.olvidar(salaID); ok {
		s.soltarCanal(canalSala(salaID))
	}
}

func (s *Servidor) publicarMensaje(c *conexion, salaID int64, texto string) {
	nombre, ok := c.nombreSala(salaID)
	if !ok {
		c.enviarJSON(map[string]any{"tipo": "error", "texto": "no estás en esa sala"})
		return
	}
	texto = strings.TrimSpace(texto)
	if texto == "" || utf8.RuneCountInString(texto) > 500 {
		c.enviarJSON(map[string]any{"tipo": "error", "texto": "el mensaje debe tener entre 1 y 500 caracteres"})
		return
	}
	ev := evento.Evento{
		EventID: evento.NuevoID(), SalaID: salaID, SalaNombre: nombre,
		Usuario: c.usuario, Texto: texto, Instancia: s.instancia, Fecha: time.Now().UTC(),
	}
	cuerpo, err := json.Marshal(ev)
	if err != nil {
		return
	}
	ctx, cancelar := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancelar()
	canal := canalSala(salaID)
	if err := s.rdb.Publish(ctx, canal, cuerpo).Err(); err != nil {
		log.Printf("[CHAT] no se pudo publicar en Redis %s: %v", canal, err)
		c.enviarJSON(map[string]any{"tipo": "error", "texto": "Redis no aceptó el mensaje"})
		return
	}
	if err := s.publicarRabbit(ctx, ev.EventID, cuerpo); err != nil {
		log.Printf("[CHAT] Redis ok pero RabbitMQ falló eventId=%s: %v", ev.EventID, err)
	}
	log.Printf("[CHAT] %s en sala %d %q publicado por %s en canal %s y exchange %s eventId=%s",
		c.usuario, salaID, texto, s.instancia, canal, rabbit.ExchangeEventos, ev.EventID)
}

func (s *Servidor) presencia(usuario string, forzarAviso bool) {
	ctx, cancelar := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelar()
	clave := "presence:" + usuario
	existia, err := s.rdb.Exists(ctx, clave).Result()
	if err != nil {
		log.Printf("[PRESENCIA] no se pudo leer %s: %v", clave, err)
		return
	}
	if err := s.rdb.Set(ctx, clave, s.instancia, ttlPresencia).Err(); err != nil {
		log.Printf("[PRESENCIA] SET %s EX 30 falló: %v", clave, err)
		return
	}
	log.Printf("[PRESENCIA] SET %s = %s EX 30", clave, s.instancia)
	if existia == 0 || forzarAviso {
		_ = s.rdb.Publish(ctx, canalPresencia, usuario).Err()
	}
}

func (s *Servidor) marcarEscribiendo(c *conexion, salaID int64) {
	if !c.estaEn(salaID) {
		return
	}
	claveRate := fmt.Sprintf("%s\x00%d", c.usuario, salaID)
	s.rateMu.Lock()
	if time.Since(s.ultimoTyping[claveRate]) < time.Second {
		s.rateMu.Unlock()
		return
	}
	s.ultimoTyping[claveRate] = time.Now()
	s.rateMu.Unlock()

	ctx, cancelar := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelar()
	clave := fmt.Sprintf("typing:%d:%s", salaID, c.usuario)
	if err := s.rdb.Set(ctx, clave, "1", ttlEscribiendo).Err(); err != nil {
		log.Printf("[ESCRIBIENDO] SET %s EX 3 falló: %v", clave, err)
		return
	}
	log.Printf("[ESCRIBIENDO] SET %s EX 3 (máximo una escritura por segundo)", clave)
	aviso, _ := json.Marshal(map[string]any{
		"tipo": "escribiendo", "salaId": salaID, "usuario": c.usuario, "activo": true,
	})
	_ = s.rdb.Publish(ctx, canalEscribiendo, aviso).Err()
}

func (s *Servidor) leerRedis() {
	for msg := range s.ps.Channel() {
		switch msg.Channel {
		case canalExpiracion:
			s.alExpirar(msg.Payload)
		case canalEscribiendo:
			s.entregarEscribiendo(msg.Payload)
		case canalPresencia:
			s.difundirPresencia()
		default:
			if strings.HasPrefix(msg.Channel, "chat:sala:") {
				s.entregarMensaje(msg.Payload)
			}
		}
	}
}

func (s *Servidor) alExpirar(clave string) {
	switch {
	case strings.HasPrefix(clave, "presence:"):
		usuario := strings.TrimPrefix(clave, "presence:")
		log.Printf("[PRESENCIA] expiró %s; %s pasa a fuera de línea", clave, usuario)
		s.difundirPresencia()
	case strings.HasPrefix(clave, "typing:"):
		resto := strings.TrimPrefix(clave, "typing:")
		salaStr, usuario, ok := strings.Cut(resto, ":")
		if !ok {
			return
		}
		salaID, err := strconv.ParseInt(salaStr, 10, 64)
		if err != nil {
			return
		}
		log.Printf("[ESCRIBIENDO] expiró %s; desaparece el indicador de %s", clave, usuario)
		s.enviarASala(salaID, map[string]any{
			"tipo": "escribiendo", "salaId": salaID, "usuario": usuario, "activo": false,
		})
	}
}

func (s *Servidor) entregarMensaje(payload string) {
	var ev evento.Evento
	if json.Unmarshal([]byte(payload), &ev) != nil || ev.SalaID == 0 {
		return
	}
	raw, _ := json.Marshal(map[string]any{
		"tipo": "mensaje", "eventId": ev.EventID, "salaId": ev.SalaID, "salaNombre": ev.SalaNombre,
		"usuario": ev.Usuario, "texto": ev.Texto, "instancia": ev.Instancia, "fecha": ev.Fecha,
	})
	n := s.enviarASala(ev.SalaID, json.RawMessage(raw))
	log.Printf("[CHAT] canal %s entregado a %d cliente(s) de %s (origen %s, de %s, eventId=%s)",
		canalSala(ev.SalaID), n, s.instancia, ev.Instancia, ev.Usuario, ev.EventID)
}

func (s *Servidor) entregarEscribiendo(payload string) {
	var aviso struct {
		SalaID  int64  `json:"salaId"`
		Usuario string `json:"usuario"`
		Activo  bool   `json:"activo"`
	}
	if json.Unmarshal([]byte(payload), &aviso) != nil || aviso.SalaID == 0 {
		return
	}
	s.enviarASala(aviso.SalaID, map[string]any{
		"tipo": "escribiendo", "salaId": aviso.SalaID, "usuario": aviso.Usuario, "activo": aviso.Activo,
	})
}

func (s *Servidor) enviarQuienesEscriben(c *conexion, salaID int64) {
	ctx, cancelar := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelar()
	var cursor uint64
	prefijo := fmt.Sprintf("typing:%d:", salaID)
	for {
		claves, siguiente, err := s.rdb.Scan(ctx, cursor, prefijo+"*", 50).Result()
		if err != nil {
			return
		}
		for _, clave := range claves {
			usuario := strings.TrimPrefix(clave, prefijo)
			ttl, err := s.rdb.TTL(ctx, clave).Result()
			if err != nil || ttl <= 0 {
				continue
			}
			c.enviarJSON(map[string]any{
				"tipo": "escribiendo", "salaId": salaID, "usuario": usuario, "activo": true,
			})
		}
		cursor = siguiente
		if cursor == 0 {
			return
		}
	}
}

type presente struct {
	Nombre    string `json:"nombre"`
	Instancia string `json:"instancia"`
}

func (s *Servidor) listarPresencia() []presente {
	ctx, cancelar := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancelar()
	var cursor uint64
	var lista []presente
	for {
		claves, siguiente, err := s.rdb.Scan(ctx, cursor, "presence:*", 100).Result()
		if err != nil {
			log.Printf("[PRESENCIA] SCAN falló: %v", err)
			return lista
		}
		for _, clave := range claves {
			inst, err := s.rdb.Get(ctx, clave).Result()
			if err != nil {
				continue
			}
			lista = append(lista, presente{Nombre: strings.TrimPrefix(clave, "presence:"), Instancia: inst})
		}
		cursor = siguiente
		if cursor == 0 {
			break
		}
	}
	sort.Slice(lista, func(i, j int) bool { return lista[i].Nombre < lista[j].Nombre })
	if lista == nil {
		lista = []presente{}
	}
	return lista
}

func (s *Servidor) difundirPresencia() {
	lista := s.listarPresencia()
	s.difundir(func(*conexion) bool { return true }, map[string]any{"tipo": "presencia", "usuarios": lista})
}

func (s *Servidor) vigilarPresencia(ctx context.Context) {
	reloj := time.NewTicker(2 * time.Second)
	defer reloj.Stop()
	var firma string
	for {
		select {
		case <-ctx.Done():
			return
		case <-reloj.C:
			lista := s.listarPresencia()
			raw, _ := json.Marshal(lista)
			if string(raw) == firma {
				continue
			}
			firma = string(raw)
			log.Printf("[PRESENCIA] la lista en línea cambió: %s", firma)
			s.difundir(func(*conexion) bool { return true }, map[string]any{"tipo": "presencia", "usuarios": lista})
		}
	}
}

func (s *Servidor) enviarASala(salaID int64, v any) int {
	return s.difundir(func(c *conexion) bool { return c.estaEn(salaID) }, v)
}

func (s *Servidor) difundir(filtro func(*conexion) bool, v any) int {
	var raw []byte
	switch valor := v.(type) {
	case json.RawMessage:
		raw = valor
	default:
		var err error
		raw, err = json.Marshal(v)
		if err != nil {
			return 0
		}
	}
	s.mu.RLock()
	lista := make([]*conexion, 0, len(s.conexiones))
	for c := range s.conexiones {
		if filtro(c) {
			lista = append(lista, c)
		}
	}
	s.mu.RUnlock()
	n := 0
	for _, c := range lista {
		if c.intentar(raw) {
			n++
			continue
		}
		c.cerrar()
	}
	return n
}

func (s *Servidor) asegurarCanal(canal string) {
	s.subMu.Lock()
	s.subs[canal]++
	primero := s.subs[canal] == 1
	s.subMu.Unlock()
	if !primero {
		return
	}
	if err := s.ps.Subscribe(context.Background(), canal); err != nil {
		log.Printf("[REDIS] no se pudo suscribir a %s: %v", canal, err)
		s.subMu.Lock()
		s.subs[canal]--
		if s.subs[canal] <= 0 {
			delete(s.subs, canal)
		}
		s.subMu.Unlock()
		return
	}
	log.Printf("[REDIS] %s suscrito a %s", s.instancia, canal)
}

func (s *Servidor) soltarCanal(canal string) {
	s.subMu.Lock()
	s.subs[canal]--
	ultimo := s.subs[canal] <= 0
	if ultimo {
		delete(s.subs, canal)
	}
	s.subMu.Unlock()
	if ultimo {
		if err := s.ps.Unsubscribe(context.Background(), canal); err != nil {
			log.Printf("[REDIS] no se pudo dejar %s: %v", canal, err)
		} else {
			log.Printf("[REDIS] %s ya no tiene clientes en %s", s.instancia, canal)
		}
	}
}

func (s *Servidor) mantenerRabbit(ctx context.Context, url string) {
	for ctx.Err() == nil {
		conn, err := rabbit.Conectar(url)
		if err != nil {
			if ctx.Err() != nil {
				return
			}
			time.Sleep(2 * time.Second)
			continue
		}
		ch, err := rabbit.Canal(conn)
		if err != nil {
			conn.Close()
			time.Sleep(2 * time.Second)
			continue
		}
		s.rabbitMu.Lock()
		s.canal = ch
		s.rabbitMu.Unlock()
		log.Printf("[CHAT] publicando en exchange %s (fanout)", rabbit.ExchangeEventos)
		aviso := conn.NotifyClose(make(chan *amqp.Error, 1))
		select {
		case <-ctx.Done():
			conn.Close()
			return
		case <-aviso:
			s.rabbitMu.Lock()
			s.canal = nil
			s.rabbitMu.Unlock()
			log.Printf("[CHAT] se cayó la conexión con RabbitMQ; reintento")
		}
	}
}

func (s *Servidor) publicarRabbit(ctx context.Context, eventID string, cuerpo []byte) error {
	var ultimo error
	for intento := 1; intento <= 3; intento++ {
		s.rabbitMu.Lock()
		ch := s.canal
		if ch == nil {
			s.rabbitMu.Unlock()
			ultimo = fmt.Errorf("sin canal RabbitMQ")
			time.Sleep(200 * time.Millisecond)
			continue
		}
		ultimo = rabbit.Publicar(ctx, ch, eventID, cuerpo)
		s.rabbitMu.Unlock()
		if ultimo == nil {
			return nil
		}
		time.Sleep(200 * time.Millisecond)
	}
	return ultimo
}

func canalSala(id int64) string { return fmt.Sprintf("chat:sala:%d", id) }

func vacio(v, porDefecto string) string {
	if v == "" {
		return porDefecto
	}
	return v
}
