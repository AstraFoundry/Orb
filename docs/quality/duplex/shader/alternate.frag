#version 120
uniform vec2 u_resolution;
uniform float u_time;

void main() {
    vec2 p = (2.0 * gl_FragCoord.xy - u_resolution) / u_resolution.y;
    float d = dot(p,p);
    if (d > 0.64) { gl_FragColor = vec4(0.03,0.03,0.05,1.0); return; }
    vec3 n = vec3(p, sqrt(0.64 - d)) / 0.8;
    float light = 0.4 + 0.6 * max(0.0, dot(n, normalize(vec3(-0.4,0.7,1.0))));
    float band = 0.5 + 0.5 * sin(12.0 * n.y + 2.0 * u_time);
    vec3 color = mix(vec3(1.0,0.45,0.05), vec3(0.45,0.1,0.9), band);
    gl_FragColor = vec4(color * light, 1.0);
}
