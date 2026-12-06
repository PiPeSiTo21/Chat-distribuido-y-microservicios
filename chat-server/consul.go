package main

import (
	"unichat/interno/consul"
)

func nuevoConsul(addr string) *consul.Cliente { return consul.NuevoCliente(addr) }

func nuevoBalanceador(c *consul.Cliente, servicio string) *consul.Balanceador {
	return consul.NuevoBalanceador(c, servicio)
}
