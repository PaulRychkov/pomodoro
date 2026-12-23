package syncer

import "time"

func (c *Client) Patience(d time.Duration) { c.patient = d }

func (m *Mirror) Patience(d time.Duration) { m.patient = d }

func (f *Forwarder) Patience(d time.Duration) { f.pages.patient = d }
